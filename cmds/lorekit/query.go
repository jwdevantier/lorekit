package main

import (
	"context"
	"fmt"
	"io"
	"time"

	spike "lorebird.dev/lorekit/internal/lorekit"
)

type queryOptions struct {
	maildir string
	limit   int
	json    bool
}

type queryReport struct {
	Query      string   `json:"query"`
	MessageIDs []string `json:"message_ids"`
}

func runQuery(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("query")
	var opts queryOptions
	fs.StringVar(&opts.maildir, "maildir", "", "maildir directory (required)")
	fs.IntVar(&opts.limit, "limit", 50, "maximum number of results")
	fs.BoolVar(&opts.json, "json", false, "emit a JSON result on stdout")
	if code := parseFlags(fs, args, stdout, stderr, writeQueryHelp, "query"); code >= 0 {
		return code
	}
	if opts.maildir == "" {
		fmt.Fprintln(stderr, "error: --maildir is required")
		fmt.Fprintln(stderr, "hint: run 'lorekit query --help' for options")
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(stderr, "error: query is required")
		fmt.Fprintln(stderr, "hint: run 'lorekit query --help' for options and query syntax")
		return 2
	}
	if fs.NArg() > 1 {
		fmt.Fprintln(stderr, "error: unexpected arguments after query (quote the query as one argument)")
		fmt.Fprintln(stderr, "hint: run 'lorekit query --help' for options and query syntax")
		return 2
	}
	query := fs.Arg(0)

	db, err := spike.OpenIndex(spike.IndexPath(opts.maildir))
	if err != nil {
		fmt.Fprintf(stderr, "error: query: %v\n", err)
		return 1
	}
	defer db.Close()
	expr, err := spike.ParseQuery(query)
	if err != nil {
		fmt.Fprintf(stderr, "error: query: %v\n", err)
		return 1
	}
	ids, err := spike.Search(ctx, db, expr, time.Now(), opts.limit)
	if err != nil {
		fmt.Fprintf(stderr, "error: query: %v\n", err)
		return 1
	}
	if ids == nil {
		ids = []string{}
	}
	if opts.json {
		if err := writeJSON(stdout, queryReport{Query: query, MessageIDs: ids}); err != nil {
			fmt.Fprintf(stderr, "error: writing result: %v\n", err)
			return 1
		}
		return 0
	}
	for _, id := range ids {
		fmt.Fprintln(stdout, id)
	}
	return 0
}
