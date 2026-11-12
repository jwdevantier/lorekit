package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"lorebird.dev/lorekit/internal/lorekit"
)

type threadOptions struct {
	maildir string
	json    bool
}

type jsonThreadNode struct {
	MessageID *string          `json:"message_id"`
	Subject   *string          `json:"subject"`
	From      *string          `json:"from"`
	Date      *string          `json:"date"`
	Children  []jsonThreadNode `json:"children"`
}

func runThread(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("thread")
	var opts threadOptions
	fs.StringVar(&opts.maildir, "maildir", "", "maildir directory (required)")
	fs.BoolVar(&opts.json, "json", false, "emit nested JSON")
	if code := parseFlags(fs, args, stdout, stderr, writeThreadHelp, "thread"); code >= 0 {
		return code
	}
	if opts.maildir == "" {
		fmt.Fprintln(stderr, "error: --maildir is required")
		fmt.Fprintln(stderr, "hint: run 'lorekit-mail thread --help' for options")
		return 2
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: exactly one MESSAGE_ID is required")
		fmt.Fprintln(stderr, "hint: run 'lorekit-mail thread --help' for usage")
		return 2
	}

	db, err := openIndex(opts.maildir)
	if err != nil {
		fmt.Fprintf(stderr, "error: thread: open index: %v\n", err)
		return 1
	}
	defer db.Close()
	messages, err := lorekit.LoadThreadMessages(ctx, db)
	if err != nil {
		fmt.Fprintf(stderr, "error: thread: load messages: %v\n", err)
		return 1
	}
	roots := lorekit.ThreadMessages(messages)
	id := bareMessageID(fs.Arg(0))
	rootIndex, ok := lorekit.BuildThreadIndex(roots)[id]
	if !ok {
		fmt.Fprintf(stderr, "error: thread: message %q not found\n", id)
		return 1
	}
	root := roots[rootIndex]
	if opts.json {
		if err := writeJSON(stdout, makeJSONThreadNode(root)); err != nil {
			fmt.Fprintf(stderr, "error: thread: writing result: %v\n", err)
			return 1
		}
		return 0
	}
	if err := writeThreadIDs(stdout, root); err != nil {
		fmt.Fprintf(stderr, "error: thread: writing result: %v\n", err)
		return 1
	}
	return 0
}

func bareMessageID(id string) string {
	return strings.Trim(strings.TrimSpace(id), "<>")
}

func makeJSONThreadNode(node *lorekit.ThreadNode) jsonThreadNode {
	out := jsonThreadNode{Children: make([]jsonThreadNode, 0, len(node.Children))}
	if node.Message != nil {
		out.MessageID = &node.Message.MessageID
		out.Subject = &node.Message.Subject
		out.From = &node.Message.From
		out.Date = &node.Message.Date
	}
	for _, child := range node.Children {
		out.Children = append(out.Children, makeJSONThreadNode(child))
	}
	return out
}

func writeThreadIDs(w io.Writer, node *lorekit.ThreadNode) error {
	if node.Message != nil {
		if _, err := fmt.Fprintln(w, node.Message.MessageID); err != nil {
			return err
		}
	}
	for _, child := range node.Children {
		if err := writeThreadIDs(w, child); err != nil {
			return err
		}
	}
	return nil
}
