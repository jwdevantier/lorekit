# lorekit

Lorekit is Lorebird's non-GUI Go toolkit. It contains reusable mail workflows, direct CLI tools, integration tests, and the foundation for an LLM agent skill and a future TUI.

## Components

| Component | Choice | Spike coverage |
|---|---|---|
| HTTP/public-inbox | `net/http`, gzip, per-socket-read deadlines | Streaming raw/gzip mbox, 300 MiB cap, Anubis, 404, partial reads, progress |
| Mail parsing | `github.com/emersion/go-message` | Headers, addresses, MIME first inline body |
| Dedup/cache | SHA-1 of bare Message-ID; JSON v2 | Overlap dedup, reconstruction, per-query dashed-ISO `rt:` state |
| SQLite | `modernc.org/sqlite` (pure Go, FTS5 included) | Exact v3-shaped schema, WAL/mmap, transactional incremental indexing |
| Query parser | Handwritten recursive descent | Words, phrases, fields, dates, parentheses, NOT/AND/OR |
| Query execution | SQLite leaves + Go set operations | Correct unary NOT and arbitrary boolean/date combinations; ordered limits |
| Lua | `github.com/arnodel/golua` v0.4.1 (Lua 5.5) | Return/global config, on_fetch/on_reply/on_send, builtins, progress sink, fetch+index and draft/send/Sent workflows |
| SMTP | `github.com/emersion/go-smtp` + `go-sasl` | Raw-message streaming, STARTTLS/implicit TLS, AUTH PLAIN, deadlines |
| Compose/maildir | Standard library | Reply construction, RFC 2822, drafts, Sent, envelopes |
| Threading/cache | In-memory JWZ-style trees | Oldest-first References linking, cycle guards, ghost roots, whole-thread expansion, data-version + count invalidation |

The query evaluator intentionally favors correctness over final-query-plan performance. It is a semantic spike: production code should lower the same AST to recursive SQL or another measured ID-set plan. Unary NOT works here, unlike the current Rust FTS5 string generation.

The fetcher improves two Rust byte/atomicity accidents: mboxrd processing does not require valid UTF-8, and messages are written through `tmp/` then renamed. The remote query and on-disk identity remain compatible.

## Layout

- `cmds/lorekit`: the executable composition root; argument parsing, dependency wiring, and output only.
- `internal/lorekit`: all private fetch, index, query, mail, Lua, SMTP, threading, and workflow implementation and tests.
- `internal/lorekit/testdata`: checked-in integration snapshots.

The `internal` boundary intentionally prevents other Go modules from depending on spike APIs. There is no public `pkg` package.

## Maildir state

Lorekit keeps its private state together:

```text
<maildir>/.lorekit/
├── index.db
└── fetch-cache.json
```

The fetch cache remains versioned, atomically replaced JSON so it stays inspectable and interoperable with non-Go tools. New indexes are created at `.lorekit/index.db`.

## Documentation

- [lorekit CLI](docs/lorekit.md) — fetching, indexing, query syntax, and Xapian syntax.
- [Maildir state](docs/lorekit_maildir_state.md) — state files, fetched message names, SQLite schema, and example queries.
- [Neolore configuration](docs/neolore_config.md) — profiles, sender, SMTP, editor, theme, menus, and key notation.
- [Neolore hooks](docs/neolore_hooks.md) — `on_fetch`, `on_reply`, `on_send`, lookup order, and examples.
- [Neolore Lua API](docs/neolore_lua_api.md) — runtime builtins, mail tables, menu API, and action callbacks.
- [Neolore Lua standard library](docs/neolore_lua_stdlib.md) — the `arr`, `map`, `path`, `str`, `json`, `time`, `regex`, and `http` globals available to configs and hooks, plus the LuaLS annotations neolore installs for editor completion.

## Commands

```sh
nix develop
go test ./...
go run ./cmds/lorekit index --maildir /path/to/maildir
go run ./cmds/lorekit query --maildir /path/to/maildir 'from:alice AND date:1w..'
go run ./cmds/lorekit fetch --maildir /path/to/maildir --query 'l:linux-mm'  # also indexes
```

## Neolore TUI

`cmds/neolore` is a Bubble Tea v2, Lua-configured, Neovim-inspired mail interface. It uses `github.com/arnodel/golua` and the same fetch/index/query/thread/Lua runtime as the CLI.

```sh
# Normally creates ~/.config/neolore/init.lua; never overwrites it.
go run ./cmds/neolore init
# Edit the printed init.lua path, then:
go run ./cmds/neolore
```

Normal startup uses Go's `os.UserConfigDir()` and exits with an actionable error if `<config>/neolore/init.lua` does not exist. The template includes commented fetch, send/SMTP, external-MTA, and editor examples without credentials.

**Space** opens a full-width which-key guide docked below the status bar, with aligned action columns and a breadcrumb footer: `s` opens live search, and `S` opens sorting, then `l` selects latest reply, `f` first message/root date, and `r` reverses the current order. **Ctrl+B** toggles the sidebar, **Tab** changes pane, **j/k** navigate, **Enter** opens views or collapses threads, **h/l** collapse/expand, **gg/G** jump, **R** reloads, **e** edits a draft, **?** shows help, and **q** quits. The mail list mirrors GTK's Tags, Subject, From, Started, and Last Reply columns.

Rendering uses Neolore-specific semantic style groups rather than control-level colors. The default is a subtle dark theme with orange borders and action keys; the selected row in the focused pane uses a dark amber background. The optional `theme` table maps groups such as `sidebar_selected`, `thread_header`, `status`, `popup`, and `action_key` to `fg`/`bg`, text attributes (`bold`, `faint`, `italic`, `underline`, `reverse`), and popup border settings. Properties merge individually with defaults. `popup_action_key` inherits `action_key` and can override it for popups.

### Floating message reader

Enter on a mail row lazily loads the raw RFC message into a floating reader. It provides a right-edge scrollbar, responsive wrapping, Lore-style quote coloring, and ordered configurable headers (default: From, To, Cc, Subject, Date, Message-ID, In-Reply-To). `j`/`k`, `Ctrl+d`/`Ctrl+u`, PageUp/PageDown, and `gg`/`G` navigate; **Esc** or **q** closes it without changing the thread selection. `h`/`l` remain the thread collapse/expand keys. Configure `message_view.headers` in `init.lua` to change the header set/order.

### Message actions and diff highlighting

The configurable `leader` (default `space`) opens message actions from either the list or floating reader: `r` then `a` creates a reply-all draft, `r` then `s` replies directly to the sender, and `f` creates a forwarded draft. Actions open the configured editor rather than sending immediately, and empty selections report `no message selected`.

Inside diffs, additions and deletions use `message_diff_add` and `message_diff_delete`; file/hunk headers use `message_diff_meta`. Quoted lines retain quote styling, and highlighting stops at the signature delimiter.

`defkey()` and `defgroup()` extend or override the root and Drafts menu trees without replacing their defaults; `setmenu()` replaces a complete menu with compact `{ sequence, handler, description }` entries. All built-in operations are available as `actions.<name>` Lua handlers. Callbacks receive the selected message's parsed fields, bare Message-ID, absolute path, and exact raw contents. They can call external programs asynchronously with `sh()`, including `b4 am` in a Git checkout or `xdg-open` for the message's lore.kernel.org page. See [Neolore configuration](docs/neolore_config.md#menus) for menu editing and
key notation, and [Neolore Lua API](docs/neolore_lua_api.md#menus) for actions
and callback returns.

### Message tags

`space T` opens the tag picker: every configured glyph is listed in its own
color as `glyph - name  on|off` for the selected message, and pressing the glyph
toggles that tag. The picker is its own menu (`menu_tags`), reachable from the
`actions.tags` action, so a `setmenu(menu_root, ...)` replacement keeps it
available by binding that action. Tagged rows render their glyphs immediately before the
subject, so the list reads `▶▾ !T subject`. Configure them in `init.lua`:

```lua
tags = {
  { "!", "#E06C60", "important" },
  { "T", "#7FA6D8", "todo" },
  { "?", "#A6C88F" },
},
```

The glyph is the tag's whole identity, so the tag database stores only glyphs
and colors and labels stay in the config; changing them never rewrites
assignments. Glyphs must be one column wide and unique, and an undefined glyph
still renders in the row's normal foreground. Tags apply to indexed mail, not
to Drafts or Sent, and they live in `<maildir>/.lorekit/tags.db` rather than
`index.db`, so tagging needs no reload and a rebuilt index keeps them. See
[maildir state](docs/lorekit_maildir_state.md#tags-database).

### Live search

`space s` (or `actions.search` from a custom menu binding) opens a full-width search panel docked below the sidebar and mail list. Queries are debounced and evaluated against SQLite while complete thread trees are cached per profile, so typing does not re-thread the corpus. Matching messages expand to whole threads. Esc/Enter closes the panel and retains the filter; **Ctrl+U** clears it; **Ctrl+H** opens floating syntax help. Invalid queries show a bold red error below the input and retain the last valid results.

### Fetching profiles

`neolore fetch --profile LABEL` runs the profile's Lua `on_fetch` hook and indexes new mail. In the TUI, **F** does the same asynchronously for the active profile, reports progress in the status bar, invalidates the cached threads, and reloads the current view. **R** only reloads the existing index without fetching.

## Test parity and integration

`RUST_TEST_MATRIX.md` maps every one of the 219 non-GUI Rust tests to Go coverage. Run the hermetic Rust/Go/Zig suite through Makac:

```sh
makac run workflows/check.lua   # from the repository root
```

The opt-in live integration test uses the checked-in `testdata/historical_linux_mm.json` snapshot: 715 archive entries and 661 unique messages for a fixed two-day range in January 2025. It verifies exact message identities, mbox/RFC parsing, incremental dedup, indexing, bodies, queries, and threading. It never uses the configured user maildirs.

```sh
makac run workflows/integration.lua       # Go only
makac run workflows/integration.lua rust  # also compare Rust fetch/index
```

The workflow retains its isolated corpus at `/tmp/lorebird-makac-integration` and runs index/query/thread benchmarks. Live counts are deliberately exact so upstream archive changes are noticed; update the snapshot only after investigating a difference.

## Library notes

- `modernc.org/sqlite` avoids CGO and includes FTS5. `mattn/go-sqlite3` is a faster CGO alternative but needs the `sqlite_fts5` build tag on every consumer.
- `go-message` has a small, established streaming MIME API. Its mbox envelope intolerance is handled at the fetch/parser boundary.
- `go-smtp` accepts an `io.Reader`, supports STARTTLS and implicit TLS, and uses `go-sasl`. `net/smtp` is frozen and lacks useful timeout control. `wneessen/go-mail` is an alternative when composition/DKIM features matter more than a small raw-message API.
- GoLua v0.4.1 implements Lua 5.5. The upgrade from v0.1.2 therefore also upgrades Lua from 5.4 to 5.5: Lua 5.5 syntax and standard-library behavior apply to configs and hooks, including global declarations, readonly variables, named varargs, and Lua 5.5 number formatting.

Research sources: <https://pkg.go.dev/modernc.org/sqlite>, <https://github.com/emersion/go-message>, <https://github.com/emersion/go-smtp>, <https://github.com/arnodel/golua>.
