package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	spike "lorebird.dev/lorekit/internal/lorekit"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "fetch":
		fs := flag.NewFlagSet("fetch", flag.ExitOnError)
		maildir := fs.String("maildir", "", "maildir path")
		query := fs.String("query", "", "public-inbox query")
		list := fs.String("list", "", "optional list path")
		_ = fs.Parse(os.Args[2:])
		result, fetchErr := spike.NewFetcher().FetchToMaildir(context.Background(), *query, *list, *maildir)
		fmt.Printf("%d new of %d total; partial=%v\n", result.NewMessages, result.TotalMessages, result.TimedOut)
		err = fetchErr
	case "index":
		fs := flag.NewFlagSet("index", flag.ExitOnError)
		maildir := fs.String("maildir", "", "maildir path")
		_ = fs.Parse(os.Args[2:])
		db, openErr := spike.OpenIndex(spike.IndexPath(*maildir))
		if openErr != nil {
			err = openErr
			break
		}
		defer db.Close()
		var n int
		n, err = spike.IndexMaildir(context.Background(), db, *maildir, nil)
		fmt.Printf("indexed %d new messages\n", n)
	case "query":
		fs := flag.NewFlagSet("query", flag.ExitOnError)
		maildir := fs.String("maildir", "", "maildir path")
		limit := fs.Int("limit", 50, "result limit")
		_ = fs.Parse(os.Args[2:])
		query := fs.Arg(0)
		db, openErr := spike.OpenIndex(spike.IndexPath(*maildir))
		if openErr != nil {
			err = openErr
			break
		}
		defer db.Close()
		var expr *spike.Expr
		expr, err = spike.ParseQuery(query)
		if err != nil {
			break
		}
		var ids []string
		ids, err = spike.Search(context.Background(), db, expr, time.Now(), *limit)
		for _, id := range ids {
			fmt.Println(id)
		}
	case "lua-check":
		fs := flag.NewFlagSet("lua-check", flag.ExitOnError)
		_ = fs.Parse(os.Args[2:])
		if fs.NArg() != 1 {
			err = fmt.Errorf("usage: lorekit lua-check FILE")
			break
		}
		vm := spike.NewLuaRuntime(os.Stdout)
		defer vm.Close()
		if err = vm.LoadFile(fs.Arg(0)); err != nil {
			break
		}
		var profiles map[string]spike.ResolvedProfile
		profiles, err = vm.ResolveAllProfiles()
		if err != nil {
			break
		}
		labels := make([]string, 0, len(profiles))
		for label := range profiles {
			labels = append(labels, label)
		}
		sort.Strings(labels)
		fmt.Printf("config OK: %d profile(s), global on_reply=%v global on_send=%v\n", len(labels), vm.HasOnReply(), vm.HasOnSend())
		for _, label := range labels {
			profile := profiles[label]
			fmt.Printf("  %s: maildir=%s views=%d on_fetch=%v on_reply=%v on_send=%v\n",
				label, profile.Maildir, len(profile.Views),
				vm.HasOnFetch(label), vm.HasOnReplyFor(label), vm.HasOnSendFor(label))
		}
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
func usage() {
	fmt.Fprintln(os.Stderr, "usage: lorekit fetch|index|query|lua-check ...")
	os.Exit(2)
}
