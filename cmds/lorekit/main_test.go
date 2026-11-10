package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const cliTestMbox = "From a@b Mon Jan 1 00:00:00 2024\n" +
	"Message-ID: <first@test>\nFrom: Alice <alice@test>\nDate: Fri, 06 Jun 2025 14:32:00 +0000\nSubject: first subject\n\nFirst body\n" +
	"From c@d Mon Jan 1 00:00:00 2024\n" +
	"Message-ID: <second@test>\nFrom: Bob <bob@test>\nDate: Sat, 07 Jun 2025 14:32:00 +0000\nSubject: second subject\n\nSecond body\n"

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestRootHelpAndUnknownCommand(t *testing.T) {
	code, stdout, stderr := runCLI(t)
	if code != 0 || !strings.Contains(stdout, "fetch") || !strings.Contains(stdout, "index") || !strings.Contains(stdout, "query") {
		t.Fatalf("root help: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("root help wrote stderr: %q", stderr)
	}

	code, stdout, stderr = runCLI(t, "nope")
	if code != 2 || stdout != "" || !strings.Contains(stderr, `unknown command "nope"`) {
		t.Fatalf("unknown command: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestHelpTopics(t *testing.T) {
	for _, command := range []string{"fetch", "index", "query"} {
		code, stdout, stderr := runCLI(t, "help", command)
		if code != 0 || stderr != "" || !strings.Contains(stdout, "Usage: lorekit "+command) {
			t.Errorf("help %s: code=%d stdout=%q stderr=%q", command, code, stdout, stderr)
		}
		code, stdout, stderr = runCLI(t, command, "--help")
		if code != 0 || stderr != "" || !strings.Contains(stdout, "Usage: lorekit "+command) {
			t.Errorf("%s --help: code=%d stdout=%q stderr=%q", command, code, stdout, stderr)
		}
	}
}

func TestFetchHelpAndValidation(t *testing.T) {
	code, stdout, stderr := runCLI(t, "fetch", "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("fetch help: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, want := range []string{"Usage: lorekit fetch", "Options:", "Examples:", "Xapian search syntax:", "https://xapian.org/docs/queryparser.html"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("fetch help missing %q", want)
		}
	}

	code, stdout, stderr = runCLI(t, "fetch", "--maildir", t.TempDir())
	if code != 2 || stdout != "" {
		t.Fatalf("missing query: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "--query is required") || !strings.Contains(stderr, "lorekit fetch --help") {
		t.Fatalf("missing query hint: %q", stderr)
	}
	if strings.Contains(stderr, "Xapian search syntax") {
		t.Fatalf("missing query dumped full help: %q", stderr)
	}

	code, stdout, stderr = runCLI(t, "fetch", "--query", "s:test")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "--maildir is required") {
		t.Fatalf("missing maildir: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	code, stdout, stderr = runCLI(t, "fetch", "--bogus")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "flag provided but not defined") {
		t.Fatalf("bad flag: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "Xapian search syntax") {
		t.Fatalf("bad flag dumped full help: %q", stderr)
	}

	code, stdout, stderr = runCLI(t, "fetch", "s:test")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "unexpected argument") {
		t.Fatalf("positional query: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestFetchIndexesAutomaticallyAndFullBypassesWatermark(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Query().Get("q"))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/plain")
		_, _ = fmt.Fprint(w, cliTestMbox)
	}))
	defer server.Close()

	dir := t.TempDir()
	code, stdout, stderr := runCLI(t, "fetch",
		"--query", "s:test", "--maildir", dir, "--base-url", server.URL, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("fetch: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	var fetched struct {
		Query           string `json:"query"`
		Maildir         string `json:"maildir"`
		NewMessages     int    `json:"new_messages"`
		TotalMessages   int    `json:"total_messages"`
		Partial         bool   `json:"partial"`
		IndexedMessages int    `json:"indexed_messages"`
	}
	if err := json.Unmarshal([]byte(stdout), &fetched); err != nil {
		t.Fatalf("fetch JSON: %v: %q", err, stdout)
	}
	if fetched.Query != "s:test" || fetched.Maildir != dir || fetched.NewMessages != 2 ||
		fetched.TotalMessages != 2 || fetched.Partial || fetched.IndexedMessages != 2 {
		t.Fatalf("fetch report: %#v", fetched)
	}

	code, stdout, stderr = runCLI(t, "index", "--maildir", dir, "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("index: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	var indexed indexReport
	if err := json.Unmarshal([]byte(stdout), &indexed); err != nil {
		t.Fatalf("index JSON: %v: %q", err, stdout)
	}
	if indexed.Maildir != dir || indexed.IndexedMessages != 0 {
		t.Fatalf("index report: %#v", indexed)
	}

	code, stdout, stderr = runCLI(t, "query", "--maildir", dir, "--json", "--limit", "10", "subject:first")
	if code != 0 || stderr != "" {
		t.Fatalf("query: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	var queried struct {
		Query      string   `json:"query"`
		MessageIDs []string `json:"message_ids"`
	}
	if err := json.Unmarshal([]byte(stdout), &queried); err != nil {
		t.Fatalf("query JSON: %v: %q", err, stdout)
	}
	if queried.Query != "subject:first" || !reflect.DeepEqual(queried.MessageIDs, []string{"first@test"}) {
		t.Fatalf("query report: %#v", queried)
	}

	mu.Lock()
	queries = nil
	mu.Unlock()
	code, stdout, stderr = runCLI(t, "fetch",
		"--query", "s:test", "--maildir", dir, "--base-url", server.URL, "--full", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("full fetch: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if err := json.Unmarshal([]byte(stdout), &fetched); err != nil {
		t.Fatalf("full fetch JSON: %v: %q", err, stdout)
	}
	if fetched.NewMessages != 0 || fetched.TotalMessages != 2 || fetched.IndexedMessages != 0 {
		t.Fatalf("full fetch report: %#v", fetched)
	}
	mu.Lock()
	gotQueries := append([]string(nil), queries...)
	mu.Unlock()
	if !reflect.DeepEqual(gotQueries, []string{"s:test"}) {
		t.Fatalf("full fetch queries: %#v", gotQueries)
	}
}

func TestQueryValidation(t *testing.T) {
	code, stdout, stderr := runCLI(t, "query", "--maildir", t.TempDir())
	if code != 2 || stdout != "" || !strings.Contains(stderr, "query is required") {
		t.Fatalf("missing query: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	code, stdout, stderr = runCLI(t, "query", "--maildir", t.TempDir(), "one", "two")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "unexpected arguments") {
		t.Fatalf("extra query args: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}
