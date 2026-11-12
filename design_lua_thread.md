# Lua and mail worker protocol

Status: design proposal, revised after review; initial Lua worker implemented
Scope: `internal/neolore` (TUI), `internal/lorekit` (Lua runtime and workflows)

## Implemented subset

`LuaWorker` now owns the configured VM on one goroutine. Typed jobs for
fetch/reply/send/menu actions use a request channel and per-job buffered reply
channels. Correlated status/progress events are asynchronous and best-effort.
Interactive `sh()` uses a reliable exec-request channel: neolore runs exactly
one subprocess through `tea.Exec`, replies with captured output, restores its
screen, and lets the Lua job continue in the background. The non-TUI fetch
command services the same exec channel using the process terminal.

Configuration still runs before ownership transfers to the worker. The second
mail/data worker, generic envelopes/JSON tracing, futures, and general job
cancellation remain future work. Worker shutdown interrupts
pending interactive requests but does not preempt Lua hooks or ordinary child
processes.

## 1. Problem and goals

`lorekit.LuaRuntime` is single-threaded and not thread-safe. It owns one Lua
state, one config table, one SMTP context, mutable progress state, and temporary
files. Bubble Tea commands can run work concurrently, but command goroutines do
not by themselves provide:

- one owner for the Lua VM;
- submission with a well-defined terminal completion;
- correlated progress and independent asynchronous events;
- cancellation of queued and running jobs;
- safe ownership of profile thread caches;
- orderly startup and shutdown.

The design uses two mailbox-style workers with typed messages:

1. a **Lua worker** that exclusively creates, owns, uses, and closes the VM;
2. a **mail/data worker** that owns index/query/raw-message/thread-cache work.

The UI sends requests and receives events/responses. It never touches either
owner's mutable state directly.

## 2. Ownership and architecture

```text
                             RQ: config/fetch/reply/send
                    ┌──────────────────────────────────┐
                    │                                  ▼
                    │                            Lua worker
                    │                       creates/owns/closes VM
                    │                                  │
                    │                 index RQ/RSP + progress EVT
                    │                                  ▼
                    │                           Mail/data worker
                    │                 index/query/raw message/thread cache
                    │                                  ▲
                    └────── typed EVT/RSP channel ─────┴──────────────────
                                      ▲
                                      │
                    RQ: query/read/search (direct to mail/data worker)
```

The Lua worker owns all VM operations, including config load/reload and all Lua
hooks. The mail/data worker owns pure-Go mail operations and returns immutable
snapshots. This prevents a long Lua hook from unnecessarily blocking local
search and message reading.

`database/sql` is safe for concurrent use, but mutable profile cache maps are
not automatically safe. Only the mail/data worker reads or replaces its cache
entries. Trees sent to the UI are immutable after publication; UI-only state
such as collapsed nodes remains in the UI.

### 2.1 Why two workers rather than one?

The VM and the mail store have independent blocking behavior:

- a network fetch or slow Lua hook can take minutes;
- local query/read operations should remain responsive during that time;
- index writes and reads can coexist using the existing SQLite/WAL model.

Start with these two workers rather than creating a worker per operation. Split
further only after measuring contention.

## 3. Mailbox and lifecycle model

Each worker is a mailbox with a bounded request queue and an ordered event /
response output path. Workers start and die with the process.

There are two lifecycle outcomes:

1. **Orderly shutdown:** the coordinator sends `shutdown` and awaits the
   worker's terminal shutdown RSP. The worker stops accepting requests, does
   its cleanup, completes outstanding work according to the rules below, and
   replies before exiting.
2. **Unexpected crash:** the worker cannot be assumed to reply. A supervisor
   observes the crash, marks pending requests `internal` where possible, logs
   the failure, and the application decides whether to terminate or restart
   the worker. Exactly-once delivery is not promised after a crash.

While a worker is alive and operating normally, every accepted request gets
exactly one terminal RSP, including cancellation and orderly shutdown.

### 3.1 Orderly shutdown sequence

The application coordinator:

1. stops accepting new UI work;
2. sends `shutdown` to each worker (or closes their request inputs after
   registering the shutdown operation);
3. cancels running jobs that should not finish naturally;
4. completes queued requests with `shutdown`;
5. waits for each worker's shutdown RSP and cleanup;
6. closes event streams and exits.

Shutdown waiting may be bounded by a context so a buggy hook cannot keep the
process alive forever. This is a local process boundary, not a distributed
 reliability protocol.

## 4. Typed RQ / RSP / EVT protocol

Use one generic envelope for correlation and lifecycle, with **typed Go
structs** for request, response, and event payloads.

```text
RQ  (id, method, data)                  UI/service -> worker
EVT (reply_to?, method, data)           worker -> UI/service
RSP (reply_to, method, data | error)    worker -> UI/service, terminal
```

Rules:

- Exactly one RSP per accepted RQ during normal worker lifetime.
- RSP is terminal for that `reply_to`.
- EVT is non-terminal and may be correlated or unbound.
- Success uses `data`; failure uses `error`, not both.
- Queue rejection (`busy`, duplicate ID, closed) is a local Submit error, not
  an accepted request requiring an RSP.

```go
type Kind string

const (
    KindRequest  Kind = "request"
    KindResponse Kind = "response"
    KindEvent    Kind = "event"
)

type Envelope struct {
    Version int       `json:"v"`
    Kind    Kind      `json:"kind"`
    ID      string    `json:"id,omitempty"`
    ReplyTo string    `json:"reply_to,omitempty"`
    Method  string    `json:"method"`
    Data    any       `json:"data,omitempty"`
    Error   *Error    `json:"error,omitempty"`
    Time    time.Time `json:"time,omitempty"`
}

type Error struct {
    Code      string `json:"code"`
    Message   string `json:"message"`
    Details   any    `json:"details,omitempty"`
    Traceback string `json:"traceback,omitempty"`
}
```

`Data` points at a method-specific struct, not an untyped JSON map:

```go
type FetchRequest struct {
    Profile string `json:"profile"`
    Maildir string `json:"maildir"`
}

type FetchResult struct {
    Indexed int `json:"indexed"`
    New     int `json:"new,omitempty"`
    Total   int `json:"total,omitempty"`
}

type QueryRequest struct {
    Profile       string `json:"profile"`
    Query         string `json:"query"`
    Limit         int    `json:"limit"`
    ExpandThreads bool   `json:"expand_threads"`
}
```

Handlers assert the expected Go type and return `invalid_request` for a wrong
payload. No JSON round-trip is used to make local calls.

Initial error codes: `invalid_request`, `unknown_method`, `not_found`,
`no_config`, `lua_error`, `cancelled`, `timeout`, `busy`, `io_error`,
`delivery_failed`, `internal`, and `shutdown`.

### 4.1 Optional JSONL tracing

Typed structs should carry JSON annotations so the protocol can be logged
without making JSON its runtime representation.

An optional instrumentation hook can emit one JSON object per line:

```json
{"v":1,"kind":"request","id":"req-1","method":"fetch","data":{"profile":"linux-mm","maildir":"/tmp/mail"}}
{"v":1,"kind":"event","reply_to":"req-1","method":"progress","data":{"phase":"indexing","done":100,"total":500}}
{"v":1,"kind":"response","reply_to":"req-1","method":"fetch","data":{"indexed":100}}
```

Tracing is for debugging, not request execution. It must be:

- optional and disabled by default;
- bounded/coalesced for progress events;
- redacted for SMTP passwords, credentials, sensitive headers, and bodies;
- size-limited where payloads may contain raw mail or large thread snapshots.

## 5. Channel ordering

A Go channel is FIFO. Use **one ordered output channel per worker** for both
EVT and RSP, and do not bypass it from handler goroutines.

Therefore:

```text
EVT(req-1)
EVT(req-1)
RSP(req-1)
```

is delivered in exactly that order when emitted sequentially by the worker.
Correlated progress emitted before completion arrives before the terminal
response. No additional ordering protocol is needed.

The guarantee applies to emission through this channel. If a future handler
starts a goroutine, that goroutine must send through the same ordered
 dispatcher and finish its correlated sends before RSP. Unbound events do not
participate in request ordering.

A UI may still choose to ignore progress for an obsolete view; channel order
and view freshness are separate concerns.

## 6. Submission and Future completion

`Submit` creates the request state before enqueueing and returns a `Future`.
Every accepted request must be awaited or discarded.

```go
future, err := client.Submit(FetchRequest{Profile: label, Maildir: maildir})
if err != nil { /* busy/closed/duplicate */ }

return m, awaitCmd(future) // never Await inside Update
```

```go
func awaitCmd(f *Future) tea.Cmd {
    return func() tea.Msg {
        env, err := f.Await(context.Background())
        return luaRequestDoneMsg{id: f.ID, env: env, err: err}
    }
}
```

`Future` operations:

- `Await(ctx)` returns the terminal RSP or a local context error;
- `Cancel()` requests cancellation through the out-of-band path;
- `Discard()` releases UI interest/local state but does not cancel the job or
  drop the worker's buffered response;
- a late RSP is drained after an Await timeout/discard so maps and goroutines
  do not leak.

Responses use a per-request channel of size one. While the client is alive,
response delivery does not depend on request-context cancellation or UI
consumption speed.

## 7. Events and backpressure

- The request queue is bounded; overflow returns `busy` immediately.
- EVT delivery is bounded and best-effort. Progress is coalesced by request and
  event type, retaining the latest value (roughly 10 Hz is enough).
- RSP delivery is reliable during normal client/worker lifetime.
- The event stream is single-consumer. Bubble Tea re-issues one subscription
  command after each received event.
- Never block a worker indefinitely on event delivery.

Lua gets a generic emitter; existing status/progress APIs become sugar:

```lua
event("fetch.progress", { phase = "downloading", done = 120, total = 500 })
status(120, 500, "downloading") -- -> correlated progress event
```

While a request runs, the owning worker attaches its `reply_to`. Events outside
a request are unbound.

## 8. Cancellation

Cancellation bypasses the request queue. Queuing a cancel behind a long fetch
would not work.

Request state and its `context.CancelFunc` are created at **submission**, not
when the worker starts handling the request:

```text
queued -> running -> completed/cancelled/shutdown
```

`Cancel(id)` works in both `queued` and `running` states. A queued cancelled
request can be skipped by the worker but still receives a terminal `cancelled`
RSP. Cancellation registration and state transitions are synchronized.

Cancellation work items:

- `FetchToMaildir` already accepts a context through HTTP;
- add `ctx.Err()` checks inside the index scan loop;
- use `exec.CommandContext` for `sh()`;
- use existing SMTP command deadlines;
- Lua hooks cannot be preempted safely. Document that hooks must cooperate or
  return promptly; a Lua debug hook can be considered later.

Cancellation and UI staleness are different:

- changing a view may make a query result stale without cancelling useful work;
- an explicit user cancel stops the actual job;
- selecting another profile need not cancel a desired background fetch;
- application shutdown cancels and completes all outstanding jobs.

## 9. Fetch orchestration and progress flow

The profile's Lua `on_fetch` hook is authoritative, so a UI fetch request goes
to the **Lua worker**. A typical built-in fetch/index flow is:

```text
UI                         Lua worker                     Mail/data worker
 │ RQ fetch(profile)              │                               │
 │───────────────────────────────>│                               │
 │                                │ run on_fetch/lorefetch         │
 │<── EVT progress (correlated) ──│                               │
 │                                │ hook returned true             │
 │                                │ RQ index(profile)              │
 │                                │───────────────────────────────>│
 │                                │<── EVT indexing progress ──────│
 │<── EVT indexing (forwarded) ───│                               │
 │                                │<── RSP index {indexed} ────────│
 │<── RSP fetch {indexed, ...} ───│                               │
```

The Lua worker awaits the mail/data result but the UI remains responsive. The
mail/data worker can concurrently serve direct local query/read requests.

`lorefetch()` currently performs HTTP inside the Lua workflow, so its progress
is emitted directly by the Lua worker. Index progress comes from the mail/data
worker and is forwarded with the original UI request ID. Shell/custom Lua fetch
hooks may produce no download counts; `indexed` remains the reliable final
result.

If a later refactor moves the built-in HTTP fetch itself into the mail/data
service, the same request/event/response chaining applies. It does not change
the UI protocol.

## 10. Initial methods

| Worker | Method | Request | Success |
|---|---|---|---|
| Lua | `config.load` / `config.reload` | `{path?}` | plain config snapshot |
| Lua | `fetch` | `FetchRequest` | `FetchResult` |
| Lua | `reply.prepare` | `{profile,message_id}` | compose `Mail` |
| Lua | `send` | `{profile,mail}` | `{delivered,sent_path?}` |
| Lua | `lua.eval` | `{code}` | `{result}` |
| Mail | `index` | `{profile,maildir}` | `{indexed}` |
| Mail | `query` | `QueryRequest` | immutable thread snapshot |
| Mail | `message` | `{profile,message_id,headers}` | raw/parsed `Mail` |
| Mail | `draft.list/save/delete` | method-specific | method-specific |
| Both | `ping` | `{}` | `{time}` |
| Both | `shutdown` | `{}` | `{}` |

The CLI may continue to call the underlying synchronous workflows directly;
workers are needed for concurrent UI execution, not to make CLI code more
complicated.

## 11. Worker loop requirements

Each handler returns typed success data or error. A deferred completion path
ensures one response during normal operation, including handler errors and
recovered panics. Correlated events are flushed through the ordered output
channel before RSP.

Panic recovery should mark the runtime/worker state suspect. Do not blindly
continue with a potentially corrupted VM; recreate it or terminate under
supervision.

`Close`/shutdown must reject new submissions, cancel or finish running work,
complete queued requests, deliver outstanding responses, and close the event
stream only after worker cleanup.

## 12. Migration

1. Add typed protocol, request state, futures, and mailbox tests.
2. Make the Lua worker construct and own the VM; return plain config snapshots.
3. Move config/fetch/send/reply hooks into the Lua worker.
4. Move cache/query/raw/index operations into the mail/data worker.
5. Replace ad-hoc progress queues with correlated ordered EVT.
6. Add queued/running cancellation and busy paths.
7. Add optional redacted JSONL tracing.
8. Migrate the TUI incrementally; keep direct synchronous CLI workflows.

## 13. Required tests

Run protocol and integration tests with `-race`:

- request success produces exactly one RSP;
- correlated events arrive before RSP in channel order;
- unbound Lua event delivery;
- Go error, Lua error, and recovered panic;
- cancellation while queued and while running, with no leaks;
- queue full returns `busy`;
- slow UI drops/coalesces progress but still receives RSP;
- duplicate IDs and invalid payload types are rejected;
- shutdown completes outstanding requests and closes streams;
- crashed worker does not cause indefinite Await;
- fetch progress can be forwarded while a direct local query completes on the
  mail/data worker.

## 14. Recommendation

Adopt the two-worker mailbox model. Keep the VM exclusively in the Lua worker,
keep mail data/cache ownership in the mail/data worker, exchange typed structs,
use one FIFO EVT/RSP channel per worker, and treat RSP as the authoritative
terminal result during normal worker lifetime. JSONL tracing is optional
observability, not the local execution format.
