package main

import (
	"fmt"
	"io"
)

func writeRootHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: lorekit-mail <command> [options]

Read messages and threads from an indexed maildir without modifying it.

Commands:
  read    Print one message as raw RFC 2822 or decoded body text
  thread  Print the complete thread containing a message
  help    Show help for a command

Run 'lorekit-mail help <command>' or 'lorekit-mail <command> --help' for details.
`)
}

func writeReadHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: lorekit-mail read --maildir DIR [--body] MESSAGE_ID

Resolve an indexed Message-ID and print its message to stdout. The default is
the exact raw RFC 2822 file. --body prints only the decoded first inline body.
Angle brackets around the Message-ID are optional.

Options:
      --maildir string
        maildir directory containing .lorekit/index.db (required)
      --body
        print decoded body text instead of the raw message
  -h, --help
        show this help
`)
}

func writeThreadHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: lorekit-mail thread --maildir DIR [--json] MESSAGE_ID

Print the complete thread containing a message, including ancestors, siblings,
and descendants. The default output is one Message-ID per line in depth-first
order with oldest siblings first. Ghost nodes are omitted from plain output.

Options:
      --maildir string
        maildir directory containing .lorekit/index.db (required)
      --json
        emit a nested JSON thread with message metadata
  -h, --help
        show this help

Every JSON node has message_id, subject, from, date, and children. Children is
always an array. A synthetic ghost node has null message metadata.
`)
}
