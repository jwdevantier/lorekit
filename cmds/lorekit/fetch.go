package main

import (
	"context"
	"fmt"
	"io"

	spike "lorebird.dev/lorekit/internal/lorekit"
)

type fetchOptions struct {
	query   string
	list    string
	maildir string
	baseURL string
	full    bool
	json    bool
}

type fetchReport struct {
	Query           string `json:"query"`
	List            string `json:"list,omitempty"`
	Maildir         string `json:"maildir"`
	NewMessages     int    `json:"new_messages"`
	TotalMessages   int    `json:"total_messages"`
	Partial         bool   `json:"partial"`
	IndexedMessages int    `json:"indexed_messages"`
}

func runFetch(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("fetch")
	var opts fetchOptions
	fs.StringVar(&opts.query, "query", "", "public-inbox Xapian query (required)")
	fs.StringVar(&opts.query, "q", "", "shorthand for --query")
	fs.StringVar(&opts.list, "list", "", "mailing list endpoint, e.g. linux-mm")
	fs.StringVar(&opts.list, "l", "", "shorthand for --list")
	fs.StringVar(&opts.maildir, "maildir", "", "maildir directory (required)")
	fs.StringVar(&opts.baseURL, "base-url", "", "public-inbox base URL")
	fs.BoolVar(&opts.full, "full", false, "ignore the per-query incremental watermark")
	fs.BoolVar(&opts.json, "json", false, "emit a JSON result on stdout")
	if code := parseFlags(fs, args, stdout, stderr, writeFetchHelp, "fetch"); code >= 0 {
		return code
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q\n", fs.Arg(0))
		fmt.Fprintln(stderr, "hint: pass the query with --query and run 'lorekit fetch --help' for options")
		return 2
	}
	if opts.query == "" {
		fmt.Fprintln(stderr, "error: --query is required")
		fmt.Fprintln(stderr, "hint: run 'lorekit fetch --help' for options and query syntax")
		return 2
	}
	if opts.maildir == "" {
		fmt.Fprintln(stderr, "error: --maildir is required")
		fmt.Fprintln(stderr, "hint: run 'lorekit fetch --help' for options")
		return 2
	}

	fetcher := spike.NewFetcher()
	if opts.baseURL != "" {
		fetcher.BaseURL = opts.baseURL
	}
	fetcher.Full = opts.full
	result, err := fetcher.FetchToMaildir(ctx, opts.query, opts.list, opts.maildir)
	if err != nil {
		fmt.Fprintf(stderr, "error: fetch: %v\n", err)
		return 1
	}
	indexed, err := indexMaildir(ctx, opts.maildir)
	if err != nil {
		fmt.Fprintf(stderr, "error: fetch succeeded, but indexing failed: %v\n", err)
		return 1
	}

	report := fetchReport{
		Query:           opts.query,
		List:            opts.list,
		Maildir:         opts.maildir,
		NewMessages:     result.NewMessages,
		TotalMessages:   result.TotalMessages,
		Partial:         result.TimedOut,
		IndexedMessages: indexed,
	}
	if opts.json {
		if err := writeJSON(stdout, report); err != nil {
			fmt.Fprintf(stderr, "error: writing result: %v\n", err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stderr, "fetched %d new of %d messages", result.NewMessages, result.TotalMessages)
	if result.TimedOut {
		fmt.Fprint(stderr, " (partial)")
	}
	fmt.Fprintf(stderr, "; indexed %d new messages\n", indexed)
	return 0
}
