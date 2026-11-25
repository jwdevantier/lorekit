# Neolore Lua API

Neolore evaluates `init.lua` with an embedded Lua 5.5 runtime. Lua's standard
libraries are available. The globals below are added before the config runs.

Neolore installs LuaLS annotations for these APIs in
`~/.config/neolore/.lua-defs`. The configuration template uses
`---@type lorekit.Config` so config fields also complete.

## Standard library modules

* `arr` - Array helpers.
* `map` - Table key/value helpers.
* `path` - Path and file operations.
* `str` - String helpers.
* `json` - JSON encode and decode.
* `time` - Time parsing and arithmetic.
* `regex` - Regular expressions.
* `http` - HTTP client.

See [neolore_lua_stdlib.md](neolore_lua_stdlib.md) for functions and return values.

## Runtime functions

### `sh(cmd [, opts])`

Runs a program without a shell. `cmd` is an array of arguments.

```lua
local result = sh({ "b4", "am", ctx.id }, { cwd = "/home/me/src/linux" })
```

* `cwd` - Working directory.
* `stdin` - String passed on standard input.
* `stdin_file` - File passed on standard input.
* `env` - Table of extra environment variables.
* `interactive` - Attach terminal stdin and mirror stderr to the terminal while
  retaining it in the result. Stdout remains captured and is not displayed, so
  credential helpers can safely return secrets. Explicit `stdin`/`stdin_file`
  takes precedence over terminal input. The Lua worker sends each interactive
  command to the frontend, which performs a scoped terminal handoff and restores
  neolore before continuing the Lua job.

For example, this lets GPG discover the TTY and display its pinentry prompt:

```lua
local result = sh(
  { "gopass", "show", "-o", "mail/smtp-password" },
  { interactive = true }
)
```

Returns:

```lua
{
  ok = boolean,
  exit_code = integer,
  stdout = string,
  stderr = string,
}
```

An empty command or unreadable `stdin_file` returns a failure table. It does not
raise a Lua error.

### `read_file(path)`

Returns file contents as a string. Raises a Lua error when the file cannot be
read.

### `write_tmpfile(contents)`

Writes `contents` to a temporary file and returns its path. The file is removed
when the Lua runtime closes.

### `mail_to_rfc2822(mail)`

Serializes a mail table as an RFC 2822 message. Returns a string.

### `lorefetch(maildir, query)`

Fetches public-inbox threads into `maildir` and updates the fetch cache.

```lua
local result = lorefetch(maildir, "l:linux-mm AND rt:1.month.ago..now")
```

Returns:

```lua
{
  ok = boolean,
  count = integer,    -- complete messages in the response
  new = integer,      -- messages written to the maildir
  timed_out = boolean, -- present only for a partial result
  error = string,      -- present when ok is false
}
```

Use this for built-in fetching. You can also call an external fetcher with
`sh()`.

### `send_smtp(rfc2822)`

Sends a message with the current profile's SMTP settings. The SMTP settings are
resolved for the active send operation.

```lua
local result = send_smtp(mail_to_rfc2822(mail))
if not result.ok then
  error(result.error)
end
return true
```

Returns:

```lua
{ ok = boolean, error = string }
```

`error` is present when `ok` is false. The result does not contain the message.

### `status(done [, total [, note]])`

Reports progress to the front end.

```lua
status(120, 500, "indexing")
status(0, nil, "fetching")
```

`total` and `note` may be omitted. With no progress sink, the call is a no-op.

### `status(text)`

Sends a one-line status message:

```lua
status("fetched 12 new messages")
```

### `event(name [, data])`

Emits an event to the front end. `data` must be nil or a JSON-compatible Lua
value: string, number, boolean, or a table without cycles.

```lua
event("status", { text = "done" })
event("custom", { count = 3, items = { "a", "b" } })
```

## Mail tables

Hooks and menu callbacks receive mail tables with these fields:

* `from` - string. Sender.
* `to` - string. Comma-separated To recipients.
* `cc` - string. Comma-separated Cc recipients.
* `bcc` - string. Comma-separated Bcc recipients.
* `subject` - string. Subject.
* `date` - string. RFC 2822 date, or `""`.
* `message_id` - string. Message-ID, or `""`.
* `in_reply_to` - string. In-Reply-To, or `""`.
* `references` - string. References chain, or `""`.
* `body_text` - string. Plain-text body.
* `headers` - table. Extra headers as `headers["Name"] = "value"`.

`on_reply` and `on_send` may modify the table in place. `mail_to_rfc2822()` reads
the current values.

## Menus

The menu identifiers are:

```lua
menu_root    -- root menu: mail list and reader
menu_drafts  -- Drafts menu
```

### `defgroup(menu, sequence, description)`

Adds or labels a group:

```lua
defgroup(menu_root, "b", "b4")
```

Intermediate groups are created automatically.

### `defkey(menu, sequence, handler [, description])`

Adds an action or replaces an action at the same sequence:

```lua
defkey(menu_root, "bb", function(ctx)
  return sh({ "b4", "am", ctx.id }, { cwd = "/home/me/src/linux" })
end, "apply patch")
```

The description defaults to `action`. An action cannot also be a prefix of
another action.

### `setmenu(menu, entries)`

Replaces a complete menu. Entries are positional:

```lua
setmenu(menu_root, {
  { "r", group = "reply" },
  { "ra", actions.reply_all, "reply all" },
  { "f", actions.forward, "forward" },
  { "q", actions.quit, "quit" },
})
```

A group entry has `group = "label"` and no handler. An action entry has a
sequence, handler, and optional description.

Key sequence notation is described in [neolore_config.md](neolore_config.md#key-notation).

## Built-in actions

* `actions.reply_all` - Reply to all.
* `actions.reply_sender` - Reply to the sender.
* `actions.forward` - Forward.
* `actions.fetch` - Fetch and index.
* `actions.search` - Open live search.
* `actions.sidebar` - Show or focus the sidebar.
* `actions.help` - Open help.
* `actions.quit` - Quit.
* `actions.send_draft` - Send the selected draft.
* `actions.edit_draft` - Edit the selected draft.
* `actions.save_draft` - Keep and close the draft.
* `actions.discard_draft` - Discard the draft.
* `actions.sort_last` - Sort by latest reply.
* `actions.sort_root` - Sort by root message.
* `actions.sort_reverse` - Reverse the current order.
* `actions.tags` - Open the tag picker (`menu_tags`).

## Menu callback context

Callbacks receive one table:

* `profile` - Active profile label.
* `maildir` - Profile maildir.
* `kind` - `"mail"` or `"draft"`.
* `path` - Absolute path to the message file.
* `filename` - Maildir-relative filename.
* `id` - Bare Message-ID.
* `mail` - Parsed mail table.
* `raw` - Exact RFC message contents.

The path and raw contents are captured before the action starts.

## Callback return values

* string - Show it in the status bar.
* `nil` or `true` - Success. Shows `<description>: done`.
* `false` - Failure.
* `sh()` result - Success or failure from `ok`; failures show `stderr`.
* `{ ok = false, error = "..." }` - Failure with a message.
* `{ ok = true, status = "..." }` - Success with custom status text.
* `actions.some_action(ctx)` - Run a built-in action.

Custom actions run in the background. `sh(..., { interactive = true })` can
request a scoped terminal handoff for credential prompts and similar helpers.
Stdout remains captured, so use the configured `editor` for full-screen programs.

Lua errors are reported as failed actions. Custom actions do not refresh the
mail view automatically; press `R` after changing maildir contents.
