package lorekit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplyAndRFC2822(t *testing.T) {
	parent := Mail{From: "Alice <alice@example.com>", To: "list@example.com", Cc: "bob@example.com, carol@example.com",
		Subject: "[PATCH v2] Fix memory leak", Date: "2024-01-15", MessageID: "<abc@def>",
		References: "<parent@def> <other@def>", BodyText: "This patch fixes...\n"}
	reply := NewReply(parent, "Riccardo", "riccardo@defmacro.it")
	if reply.To != parent.From || reply.Cc != "list@example.com, bob@example.com, carol@example.com" {
		t.Fatalf("reply recipients: %#v", reply)
	}
	if reply.Subject != "Re: [PATCH v2] Fix memory leak" {
		t.Fatal(reply.Subject)
	}
	raw := reply.ToRFC2822()
	for _, want := range []string{"In-Reply-To: <abc@def>", "References: <parent@def> <other@def> <abc@def>", "> This patch fixes...", "X-Mailer: neolore"} {
		if !strings.Contains(raw, want) {
			t.Errorf("missing %q in %s", want, raw)
		}
	}
}
func TestDraftAndSent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Drafts")
	first, err := SaveDraft(dir, "<id@host>", []byte("v1"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := SaveDraft(dir, "<id@host>", []byte("v2"))
	if err != nil || first != second {
		t.Fatal(err)
	}
	if filepath.Dir(first) != dir {
		t.Fatalf("draft is not flat: %s", first)
	}
	for _, subdir := range []string{"cur", "new", "tmp"} {
		if _, err := os.Stat(filepath.Join(dir, subdir)); !os.IsNotExist(err) {
			t.Fatalf("drafts unexpectedly contain %s: %v", subdir, err)
		}
	}
	raw, _ := os.ReadFile(second)
	if string(raw) != "v2" {
		t.Fatal(string(raw))
	}
	if err := DeleteDraft(dir, "<id@host>"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(second); !os.IsNotExist(err) {
		t.Fatalf("draft remains: %v", err)
	}
	sent, err := AppendSent(filepath.Join(t.TempDir(), "Sent"), []byte("raw"))
	if err != nil || !strings.HasSuffix(sent, ":2,S") {
		t.Fatalf("%s %v", sent, err)
	}
}
