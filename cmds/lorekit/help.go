package main

import (
	"fmt"
	"io"
)

func writeRootHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: lorekit <command> [options]

Manage a local public-inbox mail archive.

Commands:
  fetch   Download threads from a public-inbox server and index them
  index   Index messages in an existing maildir
  query   Search the local index
  help    Show help for a command

Run 'lorekit help <command>' or 'lorekit <command> --help' for details.
`)
}

func writeFetchHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: lorekit fetch --query QUERY --maildir DIR [options]

Download relevant mailing-list threads from a public-inbox server, write them
to a maildir, then index the maildir.

Options:
  -q, --query string
        public-inbox Xapian query (required)
  -l, --list string
        mailing list endpoint, e.g. linux-mm
        Without --list, the query is sent to the server's /all/ endpoint.
        This selects a per-list endpoint; it is not the same as adding l:list.
      --maildir string
        maildir directory (required; created if missing)
      --base-url string
        public-inbox base URL (default https://lore.kernel.org)
      --full
        ignore the per-query incremental watermark and search the full range
      --json
        emit a JSON result on stdout
  -h, --help
        show this help

Fetching is streamed to disk: messages are written to tmp/ and renamed into
new/ as they are parsed. A fetch that times out after receiving complete
messages is reported as partial, and those messages are indexed.

Examples:
  * all threads in the last 6 months where jane.example.org is in To or Cc
    lorekit fetch --maildir ~/mail/qemu \
      --query 'l:qemu-devel AND (t:jane@example.org OR f:jane@example.org) AND rt:6.month.ago..now'

  * limit the search to the linux-kernel endpoint
    lorekit fetch --maildir ~/mail/linux-kernel \
      --query 'tcp congestion' --list linux-kernel

  * all mail where PATCH is in the subject line of the netdev list
    lorekit fetch --maildir ~/mail/netdev --query 's:PATCH AND l:netdev'

Xapian search syntax:
public-inbox submits queries to Xapian. Queries are built from one or more
search prefixes, combined with AND, OR, NOT, and parentheses for grouping.

The following prefixes are supported by public-inbox:
    s:           match within Subject, e.g. s:"a quick brown fox"
    d:           match date-time range; git approxidate formats supported
                 Open-ended ranges such as d:last.week.. and
                 d:..2.days.ago are supported
    b:           match within message body, including text attachments
    nq:          match non-quoted text within message body
    q:           match quoted text within message body
    n:           match filename of attachment(s)
    t:           match within the To header
    c:           match within the Cc header
    f:           match within the From header
    a:           match within the To, Cc, and From headers
    tc:          match within the To and Cc headers
    l:           match contents of the List-Id header
    bs:          match within the Subject and body
    dfn:         match filename from diff
    dfa:         match diff removed (-) lines
    dfb:         match diff added (+) lines
    dfhh:        match diff hunk header context (usually a function name)
    dfctx:       match diff context lines
    dfpre:       match pre-image git blob ID
    dfpost:      match post-image git blob ID
    dfblob:      match either pre- or post-image git blob ID
    patchid:     match git patch-id --stable output
    rt:          match received time, like d: if the sender's clock was correct
    forpatchid:  match the X-For-Patch-ID mail header, e.g. forpatchid:stable
    changeid:    match the X-Change-ID mail header, e.g. changeid:stable

Most prefixes are probabilistic and support stemming and wildcards ('*').
Ranges such as d: and boolean prefixes do not support stemming or wildcards.
The upstream Xapian query parser documentation explains the syntax fully:

    https://xapian.org/docs/queryparser.html
`)
}

func writeIndexHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: lorekit index --maildir DIR [options]

Index messages in an existing maildir. Messages already present in the index
are skipped. Use this to import a maildir or rebuild an index after deleting
it.

Options:
      --maildir string
        maildir directory (required)
      --json
        emit a JSON result on stdout
  -h, --help
        show this help
`)
}

func writeQueryHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: lorekit query --maildir DIR [options] QUERY

Search the local index and print matching Message-IDs, newest first.

Options:
      --maildir string
        maildir directory (required)
      --limit int
        maximum number of results (default 50; 0 or less prints none)
      --json
        emit a JSON result on stdout
  -h, --help
        show this help

The local query language supports:
    words           prefix-matched terms
    "exact phrase"  phrase search
    addr: a:        address fields
    from: f:        From
    to: cc:         To and Cc
    subject: s:     Subject
    body: b:        body
    list: l:        List-Id
    dfn: file: path:
                    body phrase search
    date:           relative date ranges

Boolean operators are AND, OR, and NOT (case-insensitive), with precedence
NOT > AND > OR. Implicit AND is rejected; write 'hello AND world'.

Examples:
    lorekit query --maildir ~/mail/linux-mm 'from:alice AND date:1w..'
    lorekit query --maildir ~/mail/linux-mm --json 'subject:regression'
`)
}
