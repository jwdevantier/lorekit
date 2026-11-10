package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		writeRootHelp(stdout)
		return 0
	}
	switch args[0] {
	case "-h", "--help", "help":
		if len(args) == 1 {
			writeRootHelp(stdout)
			return 0
		}
		switch args[1] {
		case "fetch":
			writeFetchHelp(stdout)
			return 0
		case "index":
			writeIndexHelp(stdout)
			return 0
		case "query":
			writeQueryHelp(stdout)
			return 0
		default:
			fmt.Fprintf(stderr, "error: unknown help topic %q\n", args[1])
			fmt.Fprintln(stderr, "hint: run 'lorekit --help' for available commands")
			return 2
		}
	case "fetch":
		return runFetch(ctx, args[1:], stdout, stderr)
	case "index":
		return runIndex(ctx, args[1:], stdout, stderr)
	case "query":
		return runQuery(ctx, args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "error: unknown command %q\n\n", args[0])
		writeRootHelp(stderr)
		return 2
	}
}

func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string, stdout, stderr io.Writer, help func(io.Writer), command string) int {
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		help(stdout)
		return 0
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		fmt.Fprintf(stderr, "hint: run 'lorekit %s --help' for options\n", command)
		return 2
	}
	return -1
}

func writeJSON(w io.Writer, value any) error {
	return json.NewEncoder(w).Encode(value)
}
