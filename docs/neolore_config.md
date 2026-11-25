# Neolore configuration

Neolore reads one Lua file:

```text
~/.config/neolore/init.lua
```

The actual location comes from the platform config directory. Run
`neolore init` to create the file. It does not overwrite an existing file.
`lorekit` does not read this file.

The file is evaluated by the embedded Lua 5.5 runtime. Return a config table,
or assign one to the global `config`:

```lua
return { ... }
-- or
config = { ... }
```

Neolore requires the config file to exist before starting. On startup it also
installs LuaLS annotations in `.lua-defs/` and creates `.luarc.json` when no
LuaLS config exists.

## Top-level fields

* `sender` (table)
    * Default `name` and `email` for the From header.
* `smtp` (table)
    * Default SMTP settings for all profiles.
* `editor` (string or array)
    * External editor command.
* `leader` (string)
    * Menu leader key. Default `space`.
* `theme` (table)
    * Semantic UI style overrides.
* `tags` (array)
    * Message tags in menu order, each `{ glyph, color [, label] }`.
* `message_view` (table)
    * Header order in the message reader.
* `profiles` (table)
    * Profiles keyed by label.
* `on_fetch` (function)
    * Global fetch hook.
* `on_reply` (function)
    * Global reply hook.
* `on_send` (function)
    * Global send hook.

### `sender`

```lua
sender = {
  name = "Your Name",
  email = "you@example.com",
},
```

A profile can override `name` and `email`. Without either value, replies use
`Anonymous <unknown@localhost>`.

### `smtp`

```lua
smtp = {
  host = "smtp.example.com",
  port = 587,
  username = "you@example.com",
  password = "literal-password",
  starttls = true,
},
```

`port` defaults to 587. `starttls` is optional. Global `smtp` values are merged
with a profile's `smtp` table; profile values win.

`password` is either a string or a function that returns a string. The function
runs at send time, not at startup:

```lua
password = function()
  local result = sh(
    { "gopass", "show", "-o", "mail/smtp-password" },
    { interactive = true }
  )
  if not result.ok then error("gopass: " .. result.stderr) end
  return result.stdout
end,
```

Password strings are used exactly as written. They are not shell commands.

### `editor`

An array preserves argument boundaries:

```lua
editor = { "nvim", "+" }, -- "+" puts the cursor at the end of the draft
editor = { "code", "--wait" },
```

A string is split on whitespace. If `editor` is absent, Neolore checks
`VISUAL`, then `EDITOR`, then uses `vi`.

### `leader`

The menu leader defaults to `space`. It can be a printable character or one of
the names `comma`, `period`, and `semicolon`:

```lua
leader = "comma",
```

### `theme`

Theme entries are semantic style groups. Each group accepts:

* `fg`, `bg`
    * Color string accepted by the terminal style library.
* `bold`, `faint`, `italic`, `underline`, `reverse`
    * Boolean.
* `border`
    * `rounded`, `single`, `double`, or `thick`.
* `border_fg`
    * Border color string.

```lua
theme = {
  action_key = { fg = "#E0963D", bold = true },
  popup_action_key = { underline = true }, -- inherits action_key
  popup = { bg = "#16191D", border = "rounded", border_fg = "#D78700" },
  sidebar_selected = { bg = "#3A2A0C", bold = true },
},
```

Theme groups:

```text
app text text_subtle border status status_keys error loading
sidebar sidebar_title sidebar_profile sidebar_view sidebar_selected
thread_list thread_header thread_subject thread_from thread_date thread_selected
action_key popup popup_title popup_action_key popup_description help
message_header_label message_header_value message_body message_quote
message_diff_add message_diff_delete message_diff_meta
message_scrollbar_track message_scrollbar_thumb
search_panel search_input search_error search_icon
whichkey_panel whichkey_arrow whichkey_footer
```

`popup_action_key` inherits from `action_key`.

### `tags`

```lua
tags = {
  { "!", "#E06C60", "important" },
  { "T", "#7FA6D8", "todo" },
  { "?", "#A6C88F" },
},
```

Entries are `{ glyph, color }` or `{ glyph, color, label }`, in picker order.
The glyph is the tag: it is what a tagged message stores, what the fixed
four-column Tags column ahead of the subject renders (four glyphs at most), and
the key that toggles it, so it must occupy
exactly one terminal column and must be unique (duplicates are rejected when
the config loads). A glyph whose definition is removed keeps rendering in the
row's normal foreground, so stored tags are never lost.

Tag definitions never enter the tag database, which means restyling a color or
adding a label does not rewrite stored assignments. Toggle a tag on the
selected message from the leader menu: `space` then `T`, then the glyph. Each
entry reads `glyph - name  on|off`, using the label when there is one and the
glyph itself otherwise; tagging again untags, and Esc closes the menu. Tags
apply to indexed mail, not to Drafts or Sent. Storage is described in
[lorekit_maildir_state.md](lorekit_maildir_state.md#tags-database).

### `message_view`

```lua
message_view = {
  headers = { "From", "To", "Cc", "Subject", "Date" },
},
```

Headers are shown in this order. The default is `From`, `To`, `Cc`, `Subject`,
`Date`, `Message-ID`, `In-Reply-To`.

## Profiles

```lua
profiles = {
  ["linux-mm"] = {
    maildir = "/home/me/mail/linux-mm",

    name = "Your Name",
    email = "you@example.com",

    views = {
      { label = "last week", query = "date:1w.." },
      { label = "xarray", query = "dfn:lib/xarray.c" },
    },

    smtp = { username = "list-account@example.com" },

    on_fetch = function(profile, maildir)
      local result = lorefetch(maildir, "l:linux-mm AND rt:1.month.ago..now")
      return result.ok
    end,
  },
},
```

Profiles appear in the sidebar in file order. A profile can override `name`,
`email`, `smtp`, and any hook. `maildir` should point to an existing Maildir;
the fetch workflow creates one when needed.

`views` entries require `label` and `query`. Queries use the local query
language described in [lorekit.md](lorekit.md#querying).

## Hooks

Hooks are optional. Lookup order is:

```text
profile hook -> global hook -> built-in default
```

* `on_fetch(profile, maildir) -> boolean`
    * Fetch new mail, then allow indexing.
* `on_reply(profile, parent, mail)`
    * Modify a pre-filled reply.
* `on_send(profile, mail) -> boolean`
    * Deliver a composed message.

Returning false from `on_fetch` skips indexing. Returning false or raising an
error from `on_send` keeps the draft. See
[neolore_hooks.md](neolore_hooks.md) for hook details and the mail table.

## Menus

The generated `init.lua` includes the default menus as commented `setmenu()`
calls. Use `defkey()` and `defgroup()` for incremental changes. Use `setmenu()`
only to replace a complete menu.

`menu_root` is used in the mail list and message reader. `menu_drafts` is used
in the Drafts view. `menu_tags` is the tag picker, whose entries are generated
from the `tags` table: `defkey()` may add entries to it, but `setmenu()` cannot
replace it. They are independent.

```lua
defgroup(menu_root, "b", "b4")
defkey(menu_root, "bb", function(ctx)
  return sh({ "b4", "am", ctx.id }, { cwd = "/home/me/src/linux" })
end, "apply patch")
```

The default root binding for the picker is `T`, an entry for `actions.tags`.
Replacing `menu_root` with `setmenu()` discards it, so bind the action wherever
you want the picker:

```lua
setmenu(menu_root, {
  -- ...
  { "T", actions.tags, "tags" },
  { "q", actions.quit, "quit" },
})
```

`defkey(menu, sequence, handler [, description])` adds or replaces an action at
the exact sequence. `defgroup(menu, sequence, description)` creates or labels a
group. Intermediate groups are created automatically.

Inside a group:

* Backspace moves up one level.
* Escape closes the menu.
* A sequence can contain the leader, for example `b<spc>c`.

Menu validation:

* An action cannot also be a prefix of another action.
* An action cannot become a group without `setmenu()`.
* Exact action replacement is allowed.
* Replacing a group and its children requires `setmenu()`.

### Key notation

* Printable characters: `b`, `F`, `?`. Uppercase is distinct.
* `<spc>` - space.
* `<tab>` - Tab. `<s-tab>` - Shift+Tab.
* `<enter>` or `<cr>` - Enter.
* `<esc>` - Escape.
* `<bs>` - Backspace.
* `<c-x>` - Ctrl+x.
* `<a-x>` or `<m-x>` - Alt+x.
* `<up>`, `<down>`, `<left>`, `<right>` - arrow keys.
* `<pgup>`, `<pgdn>` - Page Up and Page Down.
* `<home>`, `<end>`, `<del>` - navigation keys.
* `<f1>` through `<f12>` - function keys.
* `<lt>` - literal `<`.

Use uppercase directly instead of `<s-a>`. Unknown keys, malformed modifiers,
empty sequences, and literal control characters are configuration errors.

See [neolore_lua_api.md](neolore_lua_api.md#menus) for menu functions,
built-in actions, callback fields, and callback return values.

## Non-interactive fetch

```text
neolore fetch --profile linux-mm
```

This runs the profile's `on_fetch` hook and then indexes the maildir.
