package lorekit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Equivalent to lorebird-gtk lua_thread::fetch_emits_status_and_indexer_progress,
// without requiring a GUI or a thread-affinity-specific VM.
func TestFetchWorkflowStatusAndIndexerProgress(t *testing.T) {
	dir := t.TempDir()
	for _, sub := range []string{"cur", "new"} {
		ensureTestDir(t, dir, sub)
	}
	writeTestMail(t, dir, "new/a", "a@example", "Alice <a@example.com>", "a", time.Now())
	writeTestMail(t, dir, "new/b", "b@example", "Bob <b@example.com>", "b", time.Now())
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`return {profiles={p={maildir="` + dir + `",on_fetch=function(label,maildir) status(5,nil,"custom"); return true end}}}`); err != nil {
		t.Fatal(err)
	}
	var progress []Progress
	n, err := vm.FetchAndIndex(context.Background(), "p", dir, func(p Progress) { progress = append(progress, p) })
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	var sawCustom, sawIndexing bool
	for _, p := range progress {
		if p.Done == 5 && p.Total == nil && p.Note == "custom" {
			sawCustom = true
		}
		if p.Done == 2 && p.Total != nil && *p.Total == 2 && p.Note == "indexing" {
			sawIndexing = true
		}
	}
	if !sawCustom || !sawIndexing {
		t.Fatalf("progress=%#v", progress)
	}
}

func ensureTestDir(t *testing.T, root, sub string) {
	t.Helper()
	if err := ensureMaildir(root); err != nil {
		t.Fatal(err)
	}
}

func TestSendMailWorkflowAutosavesDraftAndSent(t *testing.T) {
	t.Run("success_moves_draft_to_sent", func(t *testing.T) {
		dir := t.TempDir()
		vm := NewLuaRuntime(nil)
		defer vm.Close()
		if err := vm.Load(`return {profiles={p={maildir="` + dir + `"}},on_send=function(profile, mail)
			mail.headers["X-Send"]="yes"
			return true
		end}`); err != nil {
			t.Fatal(err)
		}
		message := Mail{From: "A <a@b>", To: "C <c@d>", Subject: "s", MessageID: "<id@host>", BodyText: "body", Headers: map[string]string{}}
		delivered, ok, err := vm.SendMail("p", message)
		if err != nil || !ok || delivered.Headers["X-Send"] != "yes" {
			t.Fatalf("ok=%v delivered=%#v err=%v", ok, delivered, err)
		}
		drafts, err := ListDrafts(filepath.Join(dir, DraftsSubdir))
		if err != nil || len(drafts) != 0 {
			t.Fatalf("drafts=%v err=%v", drafts, err)
		}
		sent, err := os.ReadDir(filepath.Join(dir, SentSubdir, "cur"))
		if err != nil || len(sent) != 1 || !strings.Contains(sent[0].Name(), ":2,S") {
			t.Fatalf("sent=%v err=%v", sent, err)
		}
	})

	t.Run("failure_retains_draft", func(t *testing.T) {
		dir := t.TempDir()
		vm := NewLuaRuntime(nil)
		defer vm.Close()
		if err := vm.Load(`return {profiles={p={maildir="` + dir + `"}},on_send=function() return false end}`); err != nil {
			t.Fatal(err)
		}
		message := Mail{From: "A <a@b>", To: "C <c@d>", Subject: "s", MessageID: "<id@host>", BodyText: "body", Headers: map[string]string{}}
		_, ok, err := vm.SendMail("p", message)
		if ok || err == nil || !strings.Contains(err.Error(), "returned false") {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		drafts, listErr := ListDrafts(filepath.Join(dir, DraftsSubdir))
		if listErr != nil || len(drafts) != 1 {
			t.Fatalf("drafts=%v err=%v", drafts, listErr)
		}
	})

	t.Run("password_thunk_failure_retains_draft", func(t *testing.T) {
		dir := t.TempDir()
		vm := NewLuaRuntime(nil)
		defer vm.Close()
		if err := vm.Load(`return {profiles={p={maildir="` + dir + `",smtp={host="smtp",password=function() error("secret unavailable") end}}}}`); err != nil {
			t.Fatal(err)
		}
		message := Mail{From: "A <a@b>", To: "C <c@d>", Subject: "s", MessageID: "<id@host>", BodyText: "body", Headers: map[string]string{}}
		_, ok, err := vm.SendMail("p", message)
		if ok || err == nil || !strings.Contains(err.Error(), "secret unavailable") {
			t.Fatalf("ok=%v err=%v", ok, err)
		}
		drafts, listErr := ListDrafts(filepath.Join(dir, DraftsSubdir))
		if listErr != nil || len(drafts) != 1 {
			t.Fatalf("drafts=%v err=%v", drafts, listErr)
		}
	})
}

func TestLuaLorefetchProgressAndIndex(t *testing.T) {
	mbox := `From m1
Message-ID: <a@example>
Subject: a
From: Alice <a@example.com>
Date: Sat, 01 Jan 2022 10:00:00 +0000

body a
From m2
Message-ID: <b@example>
Subject: b
From: Bob <b@example.com>
Date: Sat, 01 Jan 2022 11:00:00 +0000

body b
`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(mbox))
	}))
	defer server.Close()

	dir := t.TempDir()
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	vm.newFetcher = func() *Fetcher {
		f := NewFetcher()
		f.BaseURL, f.Client = server.URL, server.Client()
		return f
	}
	if err := vm.Load(`return {profiles={p={maildir="` + dir + `",on_fetch=function(profile,maildir)
		local r = lorefetch(maildir, "l:test")
		return r.ok
	end}}}`); err != nil {
		t.Fatal(err)
	}
	var notes []string
	n, err := vm.FetchAndIndex(context.Background(), "p", dir, func(p Progress) { notes = append(notes, p.Note) })
	if err != nil || n != 2 {
		t.Fatalf("n=%d err=%v notes=%v", n, err, notes)
	}
	for _, want := range []string{"downloading", "saving", "indexing"} {
		found := false
		for _, note := range notes {
			if note == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %q in %v", want, notes)
		}
	}
}
