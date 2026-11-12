# lorekit-mail

`lorekit-mail` is the read-only companion to `lorekit`. It resolves indexed
Message-IDs, reads mail, and retrieves complete JWZ-style threads. It does not
fetch, index, load Lua configuration, or modify the maildir.

Both commands require a maildir already indexed by `lorekit index` or
`lorekit fetch`. Message-IDs may be bare or enclosed in angle brackets.

## Reading a message

```sh
lorekit-mail read --maildir ~/mail/qemu 'message@example.com'
```

The exact raw RFC 2822 message is written to stdout. To print only the decoded
first inline body:

```sh
lorekit-mail read --maildir ~/mail/qemu --body 'message@example.com'
```

Resolution uses `.lorekit/index.db`, so imported maildir files need not use
lorekit's hashed filenames and flag-only renames are handled.

## Retrieving a thread

```sh
lorekit-mail thread --maildir ~/mail/qemu 'message@example.com'
```

The complete containing thread is printed as one bare Message-ID per line,
including ancestors, siblings, and descendants. Traversal is depth-first with
oldest siblings first. Ghost nodes are omitted from plain output.

For nested JSON with metadata:

```sh
lorekit-mail thread --maildir ~/mail/qemu --json 'message@example.com'
```

```json
{
  "message_id": "root@example.com",
  "subject": "[PATCH] target/ppc: fix something",
  "from": "Alice <alice@example.com>",
  "date": "2025-01-02T03:04:05Z",
  "children": [
    {
      "message_id": "reply@example.com",
      "subject": "Re: [PATCH] target/ppc: fix something",
      "from": "Bob <bob@example.com>",
      "date": "2025-01-03T04:05:06Z",
      "children": []
    }
  ]
}
```

`children` is always an array. A synthetic ghost node has null `message_id`,
`subject`, `from`, and `date`, with its surviving branches in `children`.
Bodies are deliberately excluded; use `read` for selected messages.
