package main

import (
	"context"
	"fmt"
	"io"

	"lorebird.dev/lorekit/internal/lorekit"
)

type readOptions struct {
	maildir string
	body    bool
}

func runRead(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("read")
	var opts readOptions
	fs.StringVar(&opts.maildir, "maildir", "", "maildir directory (required)")
	fs.BoolVar(&opts.body, "body", false, "print decoded body text")
	if code := parseFlags(fs, args, stdout, stderr, writeReadHelp, "read"); code >= 0 {
		return code
	}
	if opts.maildir == "" {
		fmt.Fprintln(stderr, "error: --maildir is required")
		fmt.Fprintln(stderr, "hint: run 'lorekit-mail read --help' for options")
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: exactly one MESSAGE_ID is required")
		fmt.Fprintln(stderr, "hint: run 'lorekit-mail read --help' for usage")
		return 2
	}

	db, err := openIndex(opts.maildir)
	if err != nil {
		fmt.Fprintf(stderr, "error: read: open index: %v\n", err)
		return 1
	}
	defer db.Close()
	message, err := lorekit.ReadRawMessageByID(ctx, db, opts.maildir, fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "error: read: %v\n", err)
		return 1
	}
	if opts.body {
		_, err = io.WriteString(stdout, message.Mail.BodyText)
	} else {
		_, err = stdout.Write(message.Raw)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: read: writing message: %v\n", err)
		return 1
	}
	return 0
}
