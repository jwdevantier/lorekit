package main

import (
	"context"
	"fmt"
	"io"

	spike "lorebird.dev/lorekit/internal/lorekit"
)

type indexOptions struct {
	maildir string
	json    bool
}

type indexReport struct {
	Maildir         string `json:"maildir"`
	IndexedMessages int    `json:"indexed_messages"`
}

func runIndex(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("index")
	var opts indexOptions
	fs.StringVar(&opts.maildir, "maildir", "", "maildir directory (required)")
	fs.BoolVar(&opts.json, "json", false, "emit a JSON result on stdout")
	if code := parseFlags(fs, args, stdout, stderr, writeIndexHelp, "index"); code >= 0 {
		return code
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n", fs.Arg(0))
		fmt.Fprintln(stderr, "hint: run 'lorekit index --help' for options")
		return 2
	}
	if opts.maildir == "" {
		fmt.Fprintln(stderr, "error: --maildir is required")
		fmt.Fprintln(stderr, "hint: run 'lorekit index --help' for options")
		return 2
	}

	indexed, err := indexMaildir(ctx, opts.maildir)
	if err != nil {
		fmt.Fprintf(stderr, "error: index: %v\n", err)
		return 1
	}
	report := indexReport{Maildir: opts.maildir, IndexedMessages: indexed}
	if opts.json {
		if err := writeJSON(stdout, report); err != nil {
			fmt.Fprintf(stderr, "error: writing result: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stderr, "indexed %d new messages\n", indexed)
	return 0
}

func indexMaildir(ctx context.Context, maildir string) (int, error) {
	db, err := spike.OpenIndex(spike.IndexPath(maildir))
	if err != nil {
		return 0, err
	}
	defer db.Close()
	return spike.IndexMaildir(ctx, db, maildir, nil)
}
