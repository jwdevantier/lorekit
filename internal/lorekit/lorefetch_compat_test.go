package lorekit

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLorefetchMboxParity(t *testing.T) {
	t.Run("single", func(t *testing.T) {
		p := NewMboxParser(strings.NewReader("From a\nMessage-ID: <a>\n\nbody\n"))
		index, msg, err := p.Next()
		if err != nil || index != 0 || !bytes.Contains(msg, []byte("body\n")) {
			t.Fatalf("%d %q %v", index, msg, err)
		}
		if _, _, err := p.Next(); !errors.Is(err, io.EOF) {
			t.Fatalf("end: %v", err)
		}
	})
	t.Run("multiple", func(t *testing.T) {
		p := NewMboxParser(strings.NewReader(testMbox))
		for i, id := range []string{"first@test", "second@test"} {
			index, msg, err := p.Next()
			if err != nil || index != i || !bytes.Contains(msg, []byte(id)) {
				t.Fatalf("%d %d %q %v", i, index, msg, err)
			}
		}
		if _, _, err := p.Next(); !errors.Is(err, io.EOF) {
			t.Fatalf("end: %v", err)
		}
	})
	t.Run("empty", func(t *testing.T) {
		if _, _, err := NewMboxParser(strings.NewReader("")).Next(); !errors.Is(err, io.EOF) {
			t.Fatal(err)
		}
	})
	for _, test := range []struct{ name, input, want string }{
		{"unescape_mboxrd_from", ">From escaped\n", "From escaped\n"},
		{"unescape_mboxrd_nested", ">>From nested\n>>>From deeper\n", ">From nested\n>>From deeper\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := string(unescapeMboxrd([]byte(test.input))); got != test.want {
				t.Fatalf("%q", got)
			}
		})
	}
}

func TestLorefetchAnubisParity(t *testing.T) {
	valid := `<script id="anubis_challenge" type="application/json">{"challenge":"abc","rules":{"algorithm":"sha256","difficulty":1}}</script>`
	doc, err := parseAnubis(valid)
	if err != nil || doc.Challenge != "abc" || doc.Rules.Difficulty != 1 {
		t.Fatalf("%#v %v", doc, err)
	}
	if _, err := parseAnubis("<html><body>hi</body></html>"); err == nil {
		t.Fatal("non-challenge accepted")
	}
	if _, err := parseAnubis("Making sure you&#39;re not a bot"); err == nil {
		t.Fatal("entity-only page accepted as JSON")
	}

	var submitted bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := r.URL.Query().Get("response")
		nonce := r.URL.Query().Get("nonce")
		sum := sha256.Sum256([]byte("abc" + nonce))
		if response != hex.EncodeToString(sum[:]) || !strings.HasPrefix(response, "0") {
			t.Errorf("bad proof %q nonce=%q", response, nonce)
		}
		submitted = true
	}))
	defer server.Close()
	f := NewFetcher()
	f.BaseURL, f.Client = server.URL, server.Client()
	if err := f.solveAnubis(context.Background(), valid, server.URL+"/all/?q=x"); err != nil || !submitted {
		t.Fatalf("%v submitted=%v", err, submitted)
	}
}

func TestLorefetchContentDetectionParity(t *testing.T) {
	gzipData := func(data string) []byte {
		var out bytes.Buffer
		w := gzip.NewWriter(&out)
		_, _ = io.WriteString(w, data)
		_ = w.Close()
		return out.Bytes()
	}
	tests := []struct {
		name       string
		data       []byte
		html, mbox bool
	}{
		{"detect_content_gzip", gzipData("From a\nMessage-ID: <a>\n\nbody\n"), false, true},
		{"detect_content_html", []byte("<html>challenge</html>"), true, false},
		{"detect_content_mbox", []byte("From a\nMessage-ID: <a>\n\nbody\n"), false, true},
		{"peek_gzip_identifies_mbox", gzipData("From a\nMessage-ID: <a>\n\nbody\n"), false, true},
		{"peek_gzip_identifies_html", gzipData("<html>challenge</html>"), true, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resp := &http.Response{Body: io.NopCloser(bytes.NewReader(test.data)), ContentLength: int64(len(test.data))}
			opened, err := NewFetcher().classifyResponse(resp)
			if err != nil {
				t.Fatal(err)
			}
			if (opened.html != nil) != test.html {
				t.Fatalf("html=%v", opened.html != nil)
			}
			if test.mbox {
				data, err := io.ReadAll(opened.body)
				opened.body.Close()
				if err != nil || !bytes.HasPrefix(data, []byte("From ")) {
					t.Fatalf("%q %v", data, err)
				}
			}
		})
	}
}

func TestLorefetchEncodingAndFilenameParity(t *testing.T) {
	encoded := url.QueryEscape("a b&c/d")
	values, err := url.ParseQuery("q=" + encoded)
	if err != nil || values.Get("q") != "a b&c/d" {
		t.Fatalf("%q %v", encoded, values)
	}
	hash := fmtSHA1("id@example")
	if len(hash) != 40 || hash != fmtSHA1("id@example") || hash == fmtSHA1("other@example") {
		t.Fatal(hash)
	}
}

func fmtSHA1(value string) string {
	// Keep this test independent of the fetch loop's local variable names.
	h := sha1.Sum([]byte(value))
	return hex.EncodeToString(h[:])
}

func TestLorefetchDateParity(t *testing.T) {
	now := time.Date(2025, 6, 8, 12, 0, 0, 0, time.UTC)
	tests := []struct{ name, header, want string }{
		{"parse_date_rfc2822", "Fri, 06 Jun 2025 14:32:00 +0000", "2025-06-06"},
		{"parse_date_no_day", "Fri, 06 Jun 2025 14:32 +0000", "2025-06-06"},
		{"parse_date_other_month", "Wed, 07 May 2025 14:32:00 +0000", "2025-05-07"},
		{"parse_date_garbage", "not a date", ""},
		{"parse_date_rejects_future", "Mon, 09 Jun 2025 14:32:00 +0000", ""},
		{"parse_date_accepts_past_and_today", "Sun, 08 Jun 2025 14:32:00 +0000", "2025-06-08"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, "From a\nMessage-ID: <a@example>\nDate: "+test.header+"\n\nbody\n")
			}))
			defer server.Close()
			f := NewFetcher()
			f.BaseURL, f.Client, f.Now = server.URL, server.Client(), func() time.Time { return now }
			dir := t.TempDir()
			if _, err := f.FetchToMaildir(context.Background(), "q", "", dir); err != nil {
				t.Fatal(err)
			}
			cache, err := loadFetchCache(dir)
			if err != nil {
				t.Fatal(err)
			}
			got := cache.queries["q"].LastDate
			if got != test.want {
				t.Fatalf("got %q want %q", got, test.want)
			}
		})
	}
}

func TestLorefetchCacheParity(t *testing.T) {
	t.Run("round_trip_and_per_query", func(t *testing.T) {
		dir := t.TempDir()
		if err := ensureMaildir(dir); err != nil {
			t.Fatal(err)
		}
		cache := &fetchCache{seen: map[string]struct{}{"abc": {}}, queries: map[string]queryState{"one": {LastDate: "2025-01-01"}, "two": {LastDate: "2025-02-02"}}}
		if err := cache.save(dir); err != nil {
			t.Fatal(err)
		}
		loaded, err := loadFetchCache(dir)
		if err != nil || len(loaded.seen) != 1 || loaded.queries["one"].LastDate != "2025-01-01" || loaded.queries["two"].LastDate != "2025-02-02" {
			t.Fatalf("%#v %v", loaded, err)
		}
	})
	for _, version := range []int{0, 1} {
		t.Run(fmt.Sprintf("version_%d_deletes", version), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(StateDir(dir), 0o755); err != nil {
				t.Fatal(err)
			}
			path := fetchCachePath(dir)
			data, _ := json.Marshal(diskCache{Version: version, Cache: []string{"stale"}})
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			cache, err := loadFetchCache(dir)
			if err != nil || len(cache.seen) != 0 {
				t.Fatalf("%#v %v", cache, err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("stale cache remains: %v", err)
			}
		})
	}
	t.Run("init_from_maildir", func(t *testing.T) {
		dir := t.TempDir()
		if err := ensureMaildir(dir); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"new/a", "cur/b:2,S"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cache, err := loadFetchCache(dir)
		if err != nil || len(cache.seen) != 2 {
			t.Fatalf("%#v %v", cache, err)
		}
		if _, ok := cache.seen["a"]; !ok {
			t.Fatal("new filename missing")
		}
		if _, ok := cache.seen["b"]; !ok {
			t.Fatal("cur flags not stripped")
		}
	})
}

func TestLorefetchMaildirValidationParity(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "mail")
	if err := ensureMaildir(dir); err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"cur", "new", "tmp"} {
		if info, err := os.Stat(filepath.Join(dir, sub)); err != nil || !info.IsDir() {
			t.Fatalf("%s %v", sub, err)
		}
	}
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureMaildir(blocker); err == nil {
		t.Fatal("file accepted as maildir")
	}
}
