# lorekit

`lorekit` fetches mail from public-inbox, indexes a maildir, and queries the
local index.

```text
lorekit fetch --query Q --maildir DIR [--list L] [--full] [--base-url URL] [--json]
lorekit index --maildir DIR [--json]
lorekit query --maildir DIR [--limit N] [--json] QUERY
```

## Fetching

```text
lorekit fetch --query 'l:linux-mm AND rt:1.month.ago..now' --maildir ~/mail/linux-mm
```

`fetch` downloads the matching threads, writes them into the maildir, then
indexes the maildir. Messages are written one at a time through `tmp/` and
renamed into `new/` as they are parsed.

A network timeout or reset does not roll back completed messages. If a download
is cut off after 800 messages, those 800 remain in `new/`, are saved in the
fetch cache, and are indexed by the same command. The incomplete trailing
message is discarded. The command reports a partial result.

* `--query` `-q`
    * public-inbox query. Required.
* `--maildir`
    * Destination maildir. Created if missing. Required.
* `--list` `-l`
    * Use a per-list endpoint, for example `linux-mm`.
* `--full`
    * Ignore the saved incremental date range.
* `--base-url`
    * public-inbox base URL. Default `https://lore.kernel.org`.
* `--json`
    * Write a JSON result to stdout.

`--list linux-mm` sends the query to the list endpoint. It is not the same as
adding `l:linux-mm` to a query sent to `/all/`.

For the same query, `fetch` remembers the newest message date and narrows the
next request to that date with a one-day overlap. `--full` disables that
narrowing. Messages already present in the maildir are still skipped.

With `--json`, fetch prints one object:

```json
{
  "query": "s:test",
  "maildir": "/home/me/mail/test",
  "new_messages": 4,
  "total_messages": 20,
  "partial": false,
  "indexed_messages": 4
}
```

### Xapian query syntax

Fetch queries are evaluated by the public-inbox server with Xapian. Terms are
combined with `AND`, `OR`, and `NOT`. Parentheses group expressions.

```text
l:qemu-devel AND (t:jane@example.org OR f:jane@example.org) AND rt:6.month.ago..now
```

Supported prefixes:

* `s:` - Subject
* `d:` - Date range
* `b:` - Body, including text attachments
* `nq:` - Non-quoted body text
* `q:` - Quoted body text
* `n:` - Attachment filename
* `t:` - To
* `c:` - Cc
* `f:` - From
* `a:` - To, Cc, and From
* `tc:` - To and Cc
* `l:` - List-Id
* `bs:` - Subject and body
* `dfn:` - Filename in a diff
* `dfa:` - Removed diff lines
* `dfb:` - Added diff lines
* `dfhh:` - Diff hunk header
* `dfctx:` - Diff context lines
* `dfpre:` - Pre-image git blob ID
* `dfpost:` - Post-image git blob ID
* `dfblob:` - Pre- or post-image git blob ID
* `patchid:` - `git patch-id --stable` output
* `rt:` - Received time
* `forpatchid:` - `X-For-Patch-ID` header
* `changeid:` - `X-Change-ID` header

Date and received-time ranges accept open ends and git-style relative values:

```text
d:last.week..
d:..2.days.ago
rt:2025-01-01..2025-01-31
rt:6.month.ago..now
```

Text prefixes support stemming and `*` wildcards. Ranges and boolean prefixes
do not. The full parser reference is at
[Xapian query parser](https://xapian.org/docs/queryparser.html)

## Indexing

`fetch` indexes automatically. Every successful fetch runs the indexer,
including a fetch that downloads no new messages. Run `index` to import an
existing maildir or refresh an index after adding messages by another program:

```text
lorekit index --maildir ~/mail/linux-mm
```

Indexing skips files already recorded in the index. To rebuild, stop any
program using the index, remove `<maildir>/.lorekit/index.db` and its `-wal` and
`-shm` sidecars, then run `lorekit index` again. See
[lorekit_maildir_state.md](lorekit_maildir_state.md).

`--json` prints:

```json
{ "maildir": "/home/me/mail/linux-mm", "indexed_messages": 0 }
```

## Querying

```text
lorekit query --maildir ~/mail/linux-mm --limit 20 'from:alice AND date:1w..'
```

Results are bare Message-IDs, newest first, one per line. `--limit` defaults to
50; a value of zero or less prints no rows. `--json` prints:

```json
{ "query": "from:alice", "message_ids": ["20250101120000.12345-1-alice@example.com"] }
```

Local query syntax:

* `word`
    * Prefix-matched full-text term.
* `"exact phrase"`
    * Phrase search.
* `addr:` `a:`
    * From, To, or Cc.
* `from:` `f:`
    * From.
* `to:`
    * To.
* `cc:`
    * Cc.
* `subject:` `s:`
    * Subject.
* `body:` `b:`
    * Body.
* `list:` `l:`
    * List-Id.
* `dfn:` `file:` `path:`
    * Body phrase search for a diff path.
* `date:RANGE`
    * Relative received-time range.

Boolean operators are `AND`, `OR`, and `NOT`, in that precedence order. Use
parentheses for other groupings. Implicit `AND` is rejected: write
`hello AND world`, not `hello world`.

Date ranges use the current time as their reference:

```text
date:30m..    last 30 minutes
date:12h..    last 12 hours
date:7d..     last 7 days
date:2w..     last 2 weeks
date:6mo..    last 6 months
date:1y..     last year
date:..7d     older than 7 days
```

`m` means minutes. `mo` means months.

The local query language is not Xapian. It runs against the local SQLite index
and supports only fields stored there. Remote prefixes such as `rt:`, `nq:`,
`q:`, `n:`, `dfa:`, `dfb:`, `dfhh:`, `dfctx:`, `patchid:`, `forpatchid:`, and
`changeid:` are not available. Use `date:` for local time filtering. `dfn:` and
its aliases search the body as a phrase because diff paths appear in patch
bodies. The separate parser keeps boolean and date combinations under local
control without requiring a Xapian index.
