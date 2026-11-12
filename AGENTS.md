# AGENTS.md — lorekit

Orientation for agents (and humans) working in this directory.

## 1. What lorekit is

Lorekit is the non-GUI, Go-based toolkit extracted from Lorebird, a mail reader for
public-inbox lists such as `lore.kernel.org`. Its long-term product is a family of
**small, focused CLI tools** that can:

- fetch mail from lore.kernel.org (public-inbox) into a maildir,
- index that maildir (SQLite + FTS5),
- thread messages (JWZ-style),
- filter with a Xapian-like query language,
- compose/reply and send mail (built-in SMTP or an external MTA).

On top of those tools the project intends to build:

1. **A discoverable CLI surface** — one or more focused commands, easy for humans and
   LLMs to use. Running a command with no arguments prints help. `cmd subcmd -h`
   describes that subcommand in detail. Subcommands should be self-describing.
2. **Agent support** — possibly a `-a`/`--agent` mode emitting structured output
   (XML, markdown, JSON, etc.) so an LLM can consume results reliably.
3. **A harness skill** — a pi/Claude-style skill that teaches an LLM to drive the
   CLI tools correctly.
4. **A TUI for humans** — the executable is `cmds/neolore`, built with Bubble Tea
   v2 on the same components as the CLI. It should be heavily driven by Lua in the
   spirit of Neovim: Go exposes functionality to a Lua API, and the platform config
   directory's `neolore/init.lua` defines queries, maildirs, send/receive/compose
   hooks, editor, styling, keybindings, and extra keybindings that pipe mail into
   external programs. `neolore init` creates a commented template; ordinary startup
   requires the config to exist. Light Bubble Tea UI customization from Lua is
   desirable; the minimum is hooks + style + keybindings.

Keep that hierarchy in mind: **core library → CLI → skill → TUI**. The TUI must not
duplicate fetch/index/query/send logic; it should consume the same internal package
and Lua runtime the CLI uses.

## 2. Current state (important)

This repository is currently a port of the main components and a nearly functioning
TUI application. Other cli commands are yet to be finalized, expect the command
surface to be reworked; some library gaps remain.

**There are no users yet.** This is a program in the making. Do not add legacy
compatibility shims, migration paths, deprecated aliases, or fallbacks for old
formats/paths merely to preserve behavior. Prefer the clean design and delete
obsolete code instead. (Data-format versioning that is genuinely part of the
current format is fine; reading abandoned historical variants is not.)

- Module: `lorebird.dev/lorekit`, Go 1.26.
- Executable: `cmds/lorekit` — argument parsing, dependency wiring, output only.
- Implementation: `internal/lorekit` (private on purpose; there is no public `pkg/`).
- Tests: `internal/lorekit/*_test.go`, plus checked-in integration data in
  `internal/lorekit/testdata/`.
- `RUST_TEST_MATRIX.md` maps all 219 non-GUI Rust tests to Go coverage. It is the
  parity contract while porting.

The CLI surface is:

```text
lorekit fetch --query Q --maildir DIR [--list L] [--full] [--base-url URL] [--json]
lorekit index --maildir DIR [--json]
lorekit query --maildir DIR [--limit N] [--json] QUERY
```

`fetch` streams the archive to the maildir and then indexes it automatically.
`index` handles existing maildirs; `query` searches the local index. The CLI is
intentionally independent of the neolore/Lua configuration: it does not load
profiles, hooks, or SMTP settings. Those belong to the TUI. Fetch/index policy is
shared through the library (`FetchAndIndex` exists for Lua-driven workflows), not
through CLI config loading.

Remaining CLI gaps include raw-message/all-header lookup and any future
compose/send surface.

## 3. Layout

```text
lorekit/
├── cmds/lorekit/          # CLI composition root: flags, wiring, output
├── cmds/neolore/          # Bubble Tea v2 TUI composition root
├── internal/neolore/      # TUI config, sidebar, thread rows, editor flow
├── internal/lorekit/      # shared implementation
│   ├── fetch.go           # public-inbox HTTP fetch, Anubis, mbox/gzip, cache
│   ├── index.go           # SQLite schema, maildir scanning, FTS5 indexing
│   ├── query.go           # query parser/AST + SQLite evaluation
│   ├── thread.go          # JWZ threading, subject grouping, thread cache
│   ├── mail.go            # Mail type, reply/RFC 2822, drafts, Sent, envelope
│   ├── smtp.go            # go-smtp delivery, STARTTLS/TLS, SASL, password cmds
│   ├── lua.go             # GoLua VM, config profiles/views/hooks, builtins
│   ├── lua_worker.go      # single-owner goroutine, CSP jobs/events/exec requests
│   ├── luadefs/           # embedded LuaLS annotations + installer
│   ├── workflow.go        # on_fetch → conditional indexing workflow
│   └── config.go          # XDG config paths, `.lorekit` state paths
├── flake.nix              # package + devShell
└── go.mod / go.sum
```

The `internal` boundary is deliberate: other modules must not depend on spike APIs.
If a public library is ever needed, that is an explicit design decision, not an
accident.

## 4. Data and on-disk invariants

Private state lives inside each maildir:

```text
<maildir>/.lorekit/index.db
<maildir>/.lorekit/fetch-cache.json
```

- Private state lives under `<maildir>/.lorekit/`; the fetch cache is versioned,
  atomically replaced JSON and intentionally inspectable/interoperable.
- The index schema is versioned (`SchemaVersion = 3`) and mirrors the Rust v3 shape:
  `mail_ndx` metadata joined to an FTS5 `mail_fts` table by `fts_rowid`.
- Maildir identity is the stable relative basename with flags stripped (`:2,...`), so
  flag-only renames do not reindex.
- Fetch dedup identity is SHA-1 of the bare Message-ID; duplicate IDs use the last
  occurrence.
- Mail files are written via `tmp/` and renamed into place for atomicity.
- Indexing uses WAL, a 2 GiB mmap target, `synchronous=NORMAL`, and one transaction.

Do not casually change schema/cache versions, state paths, or maildir naming; they
are part of the current on-disk contract within the program.

## 5. Component notes

### Fetch (`fetch.go`)

Streams public-inbox responses instead of buffering whole archives:

- `/all/` or per-list URL, POST body `x=full+threads`, browser-like headers,
  URL-escaped query.
- Handles raw mbox and gzip mbox; gzip-wrapped HTML is not mistaken for mail.
- Detects and solves Anubis proof-of-work challenges (SHA-256), retaining cookies.
- 30 s **no-progress** socket deadline, not a total-fetch deadline.
- Caps: 300 MiB response body, 8 MiB HTML.
- An interrupted tail keeps complete messages already parsed (partial result).
- `404` / “No results found” is a successful empty result.
- Incremental per-query watermark uses the newest date with a one-day overlap and
  dashed ISO lower bounds, preserving the original upper bound. `Fetcher.Full`
  bypasses the watermark while still deduplicating against the maildir cache.
- mboxrd `>From` unescaping; mbox envelope stripped at the parser boundary.
- Progress callback reports bytes/messages/phase.

### Index (`index.go`)

- First inline MIME body, legacy charset decoding via `go-message/charset`.
- Skips malformed and Message-ID-less messages.
- Recursively scans `cur/` and `new/`, skipping dotfiles/dot-directories; tolerates
  missing dirs.
- Inserts into FTS first, then metadata; deletes the FTS row if the INSERT OR IGNORE
  lost a Message-ID race.
- Exposes `IndexProgress(scanned, total)`.

### Query (`query.go`)

A recursive-descent parser produces an AST, evaluated with SQLite leaves plus Go set
operations. This preserves unary `NOT`, arbitrary boolean/date combinations, and
ordered newest-first limits more accurately than the Rust single-FTS-string lowering.

Grammar highlights:

- Bare words (prefix-matched), `"exact phrases"`, field prefixes.
- Fields/aliases: `addr|a`, `from|f`, `to`, `cc`, `subject|s`, `body|b`,
  `list|l`, `dfn|file|path`.
- Boolean `AND` / `OR` / `NOT` (case-insensitive), parentheses, precedence
  `NOT > AND > OR`.
- Implicit AND is rejected: `hello world` is a parse error; require `hello AND world`.
- Relative dates: `date:Nm|h|d|w|mo|y..` means “within the last N units”; `date:..N<unit>` means “older than N units”; bounded ranges are order-independent.
- Unknown prefixes fall back to full-text search.
- `dfn:` is sent to lore verbatim during fetch; locally it searches the body as a
  phrase (diff paths appear in patch bodies).
- Malformed queries report byte position.

### Threading (`thread.go`)

JWZ-style References linking with cycle guards, ghost nodes, oldest-first sibling
ordering, subject normalization/grouping, whole-thread expansion, depth-limited
printing, and a per-profile cache invalidated by SQLite `data_version` plus message
count. Counts exclude ghosts.

### Mail/compose/SMTP

- Reply construction removes self/sender from Cc appropriately, avoids double `Re:`,
  quotes the parent, and builds RFC 2822 with generated Date/Message-ID.
- Drafts and Sent use stable Message-ID-derived filenames; Sent gets `:2,S`.
- Envelope extraction deduplicates and validates recipients across To/Cc/Bcc.
- SMTP supports STARTTLS or implicit TLS, SASL PLAIN, and command/submission
  timeouts. Global `smtp` defaults merge with per-profile `smtp` overrides.
  Passwords are literal strings or Lua functions returning a string; functions
  run lazily at send time. Never log credentials.

### Lua (`lua.go`)

Uses `github.com/arnodel/golua` v0.4.1 (Lua 5.5). This intentionally upgraded the
runtime from Lua 5.4 to Lua 5.5, so Lua 5.5 syntax and standard-library semantics apply
to configuration and hooks. **Do not bump it casually**; newer releases may target
different Lua semantics. The VM supports both config styles:

```lua
return { profiles = { ... }, on_send = function(...) ... end }
-- or
config = { profiles = { ... }, ... }
```

Profiles contain `maildir`, optional `name`/`email`, `smtp`, `views`
(`{ label, query }`), and may override any hook. Hook resolution is
**profile -> global -> built-in default** for `on_fetch`, `on_reply`, and
`on_send`; see `docs/neolore_hooks.md`. Builtins: `sh`, `read_file`, `write_tmpfile`,
`mail_to_rfc2822`, `lorefetch`, `send_smtp`, `status`, `event`. The mail table exposes
`from`, `to`, `cc`, `bcc`, `subject`, `date`, `message_id`, `in_reply_to`,
`references`, `body_text`, and `headers`.

Neolore embeds LuaLS annotations for the standard library, builtins, config,
and menu API. `LoadConfig` installs them into `<config>/neolore/.lua-defs` when
missing or stale and creates `.luarc.json` when no LuaLS config exists. Existing
user-managed `.luarc.json`/`.luarc.jsonc` files are not overwritten; a warning
reports when they do not reference `.lua-defs`.

After synchronous configuration loading, Neolore transfers the VM to
`LuaWorker`. Its goroutine is the sole VM owner; fetch/reply/send/menu jobs use
typed request and buffered reply channels. Status/progress events are
asynchronous, and interactive `sh()` commands are executed by the frontend
through a reliable request channel. In the TUI each such command gets its own
short `tea.Exec` terminal handoff, after which the UI returns while the Lua job
continues in the background.

The Go runtime mirrors Lorebird's Lua surface:

- `sh(cmd [, opts])` returns `{ok, exit_code, stdout, stderr}`; empty commands and
  unreadable `stdin_file` return a failure table rather than raising.
- `status(done [, total [, note]])` emits `Progress` to the installed
  `ProgressSink` (silent when no sink is installed). `status(text)` emits a
  `status` event, and `event(name, data)` emits a general event.
- `lorefetch(maildir, query)` fetches and reports download/save/challenge progress
  through the same sink; it returns `{ok, count, new, timed_out?, error?}`.
- `send_smtp(rfc2822)` uses the current profile's SMTP config (set during the send
  dispatch) and validates that the message has recipients.
- `on_fetch`, `on_reply`, and `on_send` are dispatched with Lorebird-compatible
  argument tables and resolve **profile hook -> global hook -> built-in default**.
  Profile/config accessors expose theme, UI scale, margin, views, SMTP, and
  effective hook presence.

The non-GUI workflows wrap those primitives like Lorebird's Lua thread does:

- `FetchAndIndex` installs a progress sink, runs `on_fetch`, skips indexing on a
  false return, then indexes with throttled `"indexing"` progress notices.
- `SendMail` autosaves a draft before `on_send`, appends the delivered message to
  `Sent` and deletes the draft on success, and retains the draft on failure.

For the TUI era, extend this API rather than embedding shell/config parsing in Go:
Lua should define queries, maildirs, hooks, styles, and keybindings. Additional
keybindings should be able to invoke external programs with message content on
stdin. Bubble Tea customization from Lua is an explicit goal.

## 6. Building and testing

From this directory:

```sh
nix develop
go test ./...
go vet ./...
go run ./cmds/lorekit index --maildir /tmp/maildir
go run ./cmds/lorekit query --maildir /tmp/maildir 'from:alice AND date:1w..'
go run ./cmds/lorekit fetch --maildir /tmp/maildir --query 'l:linux-mm'
```

The flake builds with `CGO_ENABLED=0` (pure-Go `modernc.org/sqlite`, FTS5 included).
If you touch dependencies, run `nix build` and update `vendorHash` accordingly.

Hermetic tests are the default. The live historical integration test is opt-in:

```sh
LOREBIRD_LIVE=1 LOREBIRD_TEST_DIR=/tmp/lorekit-go \
  go test -run '^TestLiveHistoricalLinuxMM$' -v -timeout 10m ./internal/lorekit
```

It uses `testdata/historical_linux_mm.json`: a fixed two-day January 2025
`linux-mm` snapshot with 715 archive entries / 661 unique messages. It asserts exact
identities and counts. If upstream lore data changes, investigate before updating the
snapshot.

From the parent `lorebird` repository, Makac workflows run the whole suite:

```sh
makac run workflows/check.lua        # Rust + Go + Zig
makac run workflows/integration.lua  # Go live integration + benchmarks
makac run workflows/integration.lua rust  # compare Rust fetch/index
```

Those workflows invoke `nix develop path:.` from the parent and `cd` into `lorekit`.

## 7. Conventions and rules of thumb

- **CLI UX:** no args → help; `cmd -h` / `cmd subcmd -h` → detailed help. Keep stdout
  machine-consumable, diagnostics on stderr, nonzero exit on error. Prefer explicit
  flags over positional ambiguity. Design for LLM discovery and parseability.
- **No legacy compatibility:** the project has no users yet. Do not add migration
  paths, deprecated aliases, old-path fallbacks, or shims for superseded formats.
  Change the format/path and delete the old code instead. Keep only versioning that
  belongs to the current on-disk format (e.g. rejecting a wrong cache/schema version).
- **Rust parity:** parity with the Rust implementation is tracked in
  `RUST_TEST_MATRIX.md`. Do not silently diverge; document intentional differences
  in tests (see `TestCoreQueryFTSParity`).
- **Testing:** table-driven tests are the norm. Add a test for every behavior change,
  especially around fetch edge cases, incremental state, query semantics, threading,
  and config/hook resolution.
- **Errors:** return errors; do not panic on user input or malformed mail. Partial
  fetch results are preferable to discarding complete work.
- **Security/privacy:** never log SMTP passwords or tokens; resolve Lua password
  thunks only at send time. Do not touch a user's real maildirs in tests.
- **Performance:** correctness first. The current query evaluator is a semantic
  reference, not a final query plan; optimize with measurements (historical corpus
  benchmarks exist) before rewriting it.
- **Scope discipline:** keep `cmds/lorekit` thin. New behavior belongs in
  `internal/lorekit`, where the future TUI and skill can share it.
- **State:** all private files go under `<maildir>/.lorekit/`; keep cache JSON
  inspectable and writes atomic.
- **Lua:** prefer exposing capabilities to Lua over hard-coding policy in Go. Keep
  the documented API stable and test both config styles.
- **Skill/TUI work:** build on the library, not on subprocess calls to the CLI. A
  skill should document the CLI; the TUI should call the same functions directly.

## 8. Near-term priorities

1. Harden the CLI: raw-message/all-header lookup, black-box integration coverage,
   and any future compose/send surface.
2. Add raw-message/all-header lookup and expose the send lifecycle in the CLI.
3. Harden large-result SQL limits, cancellation policy, and error reporting.
4. Write the LLM harness skill against the stable CLI.
5. Build the Lua-driven TUI (fetch/index/query/thread/read/reply/send, keybindings,
   external-program piping, optional Bubble Tea customization).
6. Keep the Rust parity matrix and live integration tests green throughout.
