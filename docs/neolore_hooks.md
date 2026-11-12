# Neolore hooks

Hooks are optional Lua functions called at lifecycle points. Each hook can be
defined globally or inside a profile. Lookup order:

```text
profile hook -> global hook -> built-in default
```

A profile hook replaces the global hook. It is not called in addition to it.
The `profile` argument is the profile label string, for example `"linux-mm"`.

Hooks receive the mail table described in
[neolore_lua_api.md](neolore_lua_api.md#mail-tables). The table is mutable. Use
`mail.headers["Name"] = "value"` for extra headers.

## `on_fetch`

```lua
on_fetch(profile, maildir) -> truthy | falsy
```

Called when a fetch is requested for a profile. The hook performs the fetch.
Return truthy to index `maildir` afterward. Return falsy to skip indexing.

Without a hook, Neolore does not fetch. It indexes the existing maildir.

Built-in fetch:

```lua
profiles = {
  ["linux-mm"] = {
    maildir = "/home/me/mail/linux-mm",
    on_fetch = function(profile, maildir)
      local result = lorefetch(maildir, "l:linux-mm AND rt:1.month.ago..now")
      return result.ok
    end,
  },
},
```

External fetcher:

```lua
on_fetch = function(profile, maildir)
  return sh({ "mbsync", profile }).ok
end
```

`status()` and `lorefetch()` report progress while the fetch runs.

Equivalent to the built-in default:

```lua
on_fetch = function(profile, maildir)
  return true
end
```

## `on_reply`

```lua
on_reply(profile, parent, mail)
```

Called for `reply-all` and `reply-sender` after the reply is pre-filled and
before the draft file is written, so whatever the hook changes is what the
editor opens. `parent` is the message being replied to; treat it as read-only.
`mail` is the pre-filled reply, including From, To, Cc, Subject, Message-ID,
In-Reply-To, References, and a quoted body.

Modify `mail` in place. The return value is ignored. Forwards do not run this
hook: `forward` composes a forwarded copy, not a reply.

An error raised by the hook aborts draft creation: no draft is written, the
editor does not open, and the error appears in the status bar.

```lua
on_reply = function(profile, parent, mail)
  if parent.headers["X-Auto-Response"] or parent.from:find("noreply") then
    mail.cc = ""
  end

  mail.headers["X-Origin"] = "neolore"
  mail.body_text = mail.body_text .. "\n\n-- \nSent with neolore\n"
end
```

Without a hook, the pre-filled reply is used unchanged.

## `on_send`

```lua
on_send(profile, mail) -> truthy | falsy
```

Called when a composed message is sent. The hook performs delivery.

Return truthy on success. Neolore appends the delivered message to `Sent` and
deletes the autosaved draft. Return falsy or raise an error on failure; the
draft is retained.

`mail` is mutable. Changes are included in the delivered message and the `Sent`
copy.

SMTP passwords written as Lua functions run lazily, only when delivery actually
needs credentials: inside `send_smtp()` or when a profile has no `on_send` hook
and neolore falls back to its built-in SMTP delivery. A hook that pipes to an
external MTA, writes a file, or otherwise never uses SMTP does not run the
password function at all.

In the TUI, the complete send operation runs through Bubble Tea's terminal
handoff. Neolore leaves the alternate screen and restores normal terminal input
before running `on_send`. Pass `{ interactive = true }` to `sh()` for an
interactive secret-store command. This attaches terminal stdin and mirrors
stderr, allowing `gopass`/GPG pinentry to discover and use the TTY, while stdout
remains captured so the password is not displayed. The neolore screen returns
when delivery finishes or fails.

Built-in SMTP:

```lua
on_send = function(profile, mail)
  local result = send_smtp(mail_to_rfc2822(mail))
  if not result.ok then
    error("send failed: " .. result.error)
  end
  return true
end
```

External MTA:

```lua
on_send = function(profile, mail)
  local result = sh(
    { "msmtp", "-a", "fastmail", "-t" },
    { stdin = mail_to_rfc2822(mail) }
  )
  if not result.ok then
    error("msmtp failed: " .. result.stderr)
  end
  return true
end
```

Without an `on_send` hook, Neolore sends with the effective SMTP settings for
the profile. The SMTP envelope is derived from the message headers, including
Bcc. If neither a hook nor SMTP settings exist, sending fails with:

```text
no on_send hook and no smtp config
```

Equivalent to the built-in default:

```lua
on_send = function(profile, mail)
  local result = send_smtp(mail_to_rfc2822(mail))
  if not result.ok then
    error(result.error)
  end
  return true
end
```

## Notes

* A profile hook replaces the global hook for that profile.
* `on_reply` changes are read from the mail table, not from the return value.
* `on_send` failure retains the draft.
* SMTP password functions run at send time. Do not print or log passwords.
