# Maildir state

`lorekit` and `neolore` use a normal Maildir plus a private state directory:

```text
<maildir>/
├── cur/
├── new/
├── tmp/
└── .lorekit/
    ├── fetch-cache.json
    └── index.db
```

This document describes that state for programs that read or write it directly.
Normal use should go through `lorekit` or `neolore`.

## Files

* `.lorekit/index.db` - SQLite index of messages in `cur/` and `new/`.
* `.lorekit/index.db-wal` - SQLite write-ahead log while the index is open.
* `.lorekit/index.db-shm` - SQLite shared-memory file while the index is open.
* `.lorekit/fetch-cache.json` - Fetched message names and per-query date watermarks.

The index is created on the first index run.

## Fetch cache

`fetch-cache.json` is versioned JSON. The current version is 2:

```json
{
  "version": 2,
  "cache": ["0c3f...", "8a71..."],
  "queries": {
    "l:linux-mm AND rt:1.month.ago..now": {
      "last_date": "2025-01-31"
    }
  }
}
```

* `cache` contains bare filenames written by the fetcher, without paths or
  Maildir flags.
* `queries` keeps the newest message `Date` seen for each query. It is used to
  narrow the next fetch unless `--full` is used.
* A missing or invalid cache is rebuilt by scanning `new/` and `cur/`.
* The file is replaced atomically through a temporary file.

## Message names

Fetched messages are named from the Message-ID:

```text
sha1(bare Message-ID)
```

The hash is lowercase hexadecimal. The bare Message-ID has no angle brackets.
For example, `<abc@example.com>` becomes the SHA-1 of `abc@example.com`.

New messages are written to `tmp/` and renamed to `new/<hash>`. If one message
has multiple `Message-ID` headers, the last header is used. Messages moved to
`cur/` keep standard Maildir flags such as `:2,S`.

Index identity is the maildir-relative path with `:2` flags stripped:

```text
new/0c3f...    and    cur/0c3f...:2,S    are the same message
```

A flag-only rename therefore does not reindex the message.

## Index database

`index.db` is SQLite. The schema version is stored in `PRAGMA user_version` and
is currently 3.

If the version is lower than 3, the tables are dropped and recreated. No
migration is performed. The next index run rebuilds the data.

Open the database read-only if you only inspect it. Do not write to the tables;
use `lorekit index` to update the index.

The index uses WAL, `synchronous=NORMAL`, and one transaction per index run.

## Tags database

Message tags are authored data and live in a separate database:

```text
<maildir>/.lorekit/tags.db
```

```sql
CREATE TABLE mail_tag (
    message_id TEXT PRIMARY KEY,
    tags TEXT NOT NULL
);
```

* `message_id` - Bare Message-ID, matching `mail_ndx.message_id`.
* `tags` - Ordered glyphs, for example `!T`. The glyph is the tag; its color is
  config, not data. Rows are deleted when the last glyph is removed, so the
  table stays proportional to the number of tagged messages.

`index.db` is derived from the maildir and may be deleted and rebuilt; `tags.db`
is not. Recreating the index never touches it, and a version bump cannot drop
it. Nothing in the program deletes the table; future schema changes must ALTER
it in place.

### `mail_ndx`

```sql
CREATE TABLE mail_ndx (
    message_id TEXT PRIMARY KEY,
    refs TEXT,
    subject TEXT,
    from_addr TEXT,
    date TEXT,
    received_ts INTEGER,
    filename TEXT NOT NULL UNIQUE,
    to_addr TEXT,
    cc_addr TEXT,
    in_reply_to TEXT,
    fts_rowid INTEGER
);
CREATE INDEX idx_mail_ndx_received_ts ON mail_ndx(received_ts);
```

* `message_id` - Bare Message-ID, without angle brackets.
* `refs` - Space-separated bare References IDs. Empty string when absent.
* `subject` - Decoded Subject. NULL when empty.
* `from_addr` - First From address. NULL when absent.
* `date` - RFC 3339 Date header value. NULL when absent.
* `received_ts` - Unix seconds, used for ordering.
* `filename` - Path relative to the maildir, with Maildir flags removed.
* `to_addr` - Comma-separated To addresses. NULL when absent.
* `cc_addr` - Comma-separated Cc addresses. NULL when absent.
* `in_reply_to` - Last In-Reply-To ID, without angle brackets. NULL when absent.
* `fts_rowid` - Matching `mail_fts.rowid`.

`received_ts` uses the last `Received` header date when it parses and is after
2000-01-01. Otherwise it uses the `Date` header. Messages without a usable date
get `0`.

The `filename` value is stable across Maildir flag changes. For example,
`cur/abc:2,S` is stored as `cur/abc`.

### `mail_fts`

```sql
CREATE VIRTUAL TABLE mail_fts USING fts5(
    message_id, date, "from", subject, "to", cc, list_id, body
);
```

`mail_fts` is a standalone FTS5 table. It stores its own copy of the searchable
text, not an external-content view. `mail_ndx.fts_rowid` matches
`mail_fts.rowid`.

* `message_id` - Bare Message-ID.
* `date` - RFC 3339 Date value.
* `from` - First From address.
* `subject` - Decoded Subject.
* `to` - To addresses.
* `cc` - Cc addresses.
* `list_id` - Trimmed `List-Id` header.
* `body` - Text of the first MIME body part.

Empty values are stored as SQL NULL where the schema allows it.

## Example queries

Message count:

```sql
SELECT count(*) FROM mail_ndx;
```

Newest messages:

```sql
SELECT message_id, subject, received_ts
FROM mail_ndx
ORDER BY received_ts DESC
LIMIT 20;
```

Stored body for one message:

```sql
SELECT body
FROM mail_fts
WHERE rowid = (
  SELECT fts_rowid FROM mail_ndx WHERE message_id = 'abc@example.com'
);
```

FTS search:

```sql
SELECT m.message_id, m.subject
FROM mail_fts
JOIN mail_ndx AS m ON m.fts_rowid = mail_fts.rowid
WHERE mail_fts MATCH 'subject:"regression"'
ORDER BY m.received_ts DESC;
```

FTS5 syntax differs from the `lorekit query` language. The local query parser
handles boolean and date operations in Go, then uses FTS5 for text leaves.
