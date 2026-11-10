package lorekit

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testMbox = "From a@b Mon Jan 1 00:00:00 2024\n" +
	"Message-ID: <first@test>\nFrom: Alice <alice@test>\nDate: Fri, 06 Jun 2025 14:32:00 +0000\nSubject: first\n\n>From escaped\n" +
	"From b@c Mon Jan 1 00:00:00 2024\n" +
	"Message-ID: <second@test>\nFrom: Bob <bob@test>\nDate: Sat, 07 Jun 2025 14:32:00 +0000\nSubject: second\n\nSecond body\n"

func gzipMbox(t *testing.T) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = io.WriteString(w, testMbox)
	_ = w.Close()
	return out.Bytes()
}

func TestFetchStreamingGzipDedupAndIncremental(t *testing.T) {
	var mu sync.Mutex
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Query().Get("q"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/gzip")
		_, _ = w.Write(gzipMbox(t))
	}))
	defer server.Close()
	dir := t.TempDir()
	f := NewFetcher()
	f.BaseURL = server.URL
	f.Client = server.Client()
	f.Now = func() time.Time { return time.Date(2025, 6, 8, 0, 0, 0, 0, time.UTC) }
	first, err := f.FetchToMaildir(context.Background(), "s:test", "", dir)
	if err != nil || first.NewMessages != 2 || first.TotalMessages != 2 {
		t.Fatalf("first %#v: %v", first, err)
	}
	second, err := f.FetchToMaildir(context.Background(), "s:test", "", dir)
	if err != nil || second.NewMessages != 0 || second.TotalMessages != 2 {
		t.Fatalf("second %#v: %v", second, err)
	}
	f.Full = true
	third, err := f.FetchToMaildir(context.Background(), "s:test", "", dir)
	if err != nil || third.NewMessages != 0 || third.TotalMessages != 2 {
		t.Fatalf("full %#v: %v", third, err)
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "new"))
	if len(entries) != 2 {
		t.Fatalf("files: %d", len(entries))
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "new", entries[0].Name()))
	if bytes.Contains(raw, []byte("\n>From escaped")) || !bytes.Contains(raw, []byte("\nFrom escaped")) {
		t.Fatalf("mboxrd unescape failed")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(queries) != 3 || queries[0] != "s:test" || queries[1] != "s:test rt:2025-06-06.." || queries[2] != "s:test" {
		t.Fatalf("queries: %#v", queries)
	}
}

func TestFetchNoResultsAndAnubis(t *testing.T) {
	t.Run("404", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(404)
			_, _ = io.WriteString(w, "No results found")
		}))
		defer server.Close()
		f := NewFetcher()
		f.BaseURL = server.URL
		f.Client = server.Client()
		got, err := f.FetchToMaildir(context.Background(), "x", "", t.TempDir())
		if err != nil || got.TotalMessages != 0 {
			t.Fatalf("%#v %v", got, err)
		}
	})
	t.Run("anubis", func(t *testing.T) {
		challenged := false
		var server *httptest.Server
		server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "pass-challenge") {
				challenged = true
				return
			}
			if !challenged {
				_, _ = io.WriteString(w, `<script id="anubis_challenge" type="application/json">{"challenge":"abc","rules":{"algorithm":"sha256","difficulty":0,"report_as":0}}</script>`)
				return
			}
			_, _ = w.Write(gzipMbox(t))
		}))
		defer server.Close()
		f := NewFetcher()
		f.BaseURL = server.URL
		f.Client = server.Client()
		f.Now = func() time.Time { return time.Date(2025, 6, 8, 0, 0, 0, 0, time.UTC) }
		got, err := f.FetchToMaildir(context.Background(), "x", "", t.TempDir())
		if err != nil || got.NewMessages != 2 {
			t.Fatalf("%#v %v", got, err)
		}
	})
}

func TestDuplicateMessageIDUsesLast(t *testing.T) {
	const raw = "From a\nMessage-ID: <first@example>\nMessage-ID: <last@example>\nDate: Fri, 06 Jun 2025 14:32:00 +0000\n\nbody\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, raw) }))
	defer server.Close()
	f := NewFetcher()
	f.BaseURL = server.URL
	f.Client = server.Client()
	dir := t.TempDir()
	result, err := f.FetchToMaildir(context.Background(), "x", "", dir)
	if err != nil || result.NewMessages != 1 {
		t.Fatalf("%#v %v", result, err)
	}
	last := fmt.Sprintf("%x", sha1.Sum([]byte("last@example")))
	first := fmt.Sprintf("%x", sha1.Sum([]byte("first@example")))
	if _, err := os.Stat(filepath.Join(dir, "new", last)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new", first)); !os.IsNotExist(err) {
		t.Fatalf("first ID unexpectedly stored: %v", err)
	}
}

func TestIncrementalQuery(t *testing.T) {
	for _, test := range []struct{ q, date, want string }{
		{"s:linux-kernel", "2025-06-08", "s:linux-kernel rt:2025-06-07.."},
		{"s:lk rt:6.weeks.ago..1.month.ago", "2025-03-15", "s:lk rt:2025-03-14..1.month.ago"},
		{"s:support:foo", "2024-03-01", "s:support:foo rt:2024-02-29.."},
	} {
		if got := buildIncrementalQuery(test.q, test.date); got != test.want {
			t.Errorf("got %q want %q", got, test.want)
		}
	}
}

type brokenReader struct{ data []byte }

func (r *brokenReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}
func TestMboxParserDropsInterruptedTail(t *testing.T) {
	p := NewMboxParser(&brokenReader{data: []byte("From a\nMessage-ID: <a>\n\nA\nFrom b\nMessage-ID: <b>\n\npartial")})
	_, msg, err := p.Next()
	if err != nil || !bytes.Contains(msg, []byte("<a>")) {
		t.Fatalf("first %q %v", msg, err)
	}
	_, msg, err = p.Next()
	if !errors.Is(err, io.ErrUnexpectedEOF) || msg != nil {
		t.Fatalf("tail %q %v", msg, err)
	}
}
func TestIdleTimeoutConn(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	conn := &idleTimeoutConn{Conn: a, idle: 10 * time.Millisecond}
	_, err := conn.Read(make([]byte, 1))
	var netErr net.Error
	if !errors.As(err, &netErr) || !netErr.Timeout() {
		t.Fatalf("not timeout: %v", err)
	}
}
