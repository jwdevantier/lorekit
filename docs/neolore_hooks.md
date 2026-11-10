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

Called before the compose window opens. `parent` is the message being replied
to; treat it as read-only. `mail` is the pre-filled reply, including From, To,
Cc, Subject, Message-ID, In-Reply-To, References, and a quoted body.

Modify `mail` in place. The return value is ignored.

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
