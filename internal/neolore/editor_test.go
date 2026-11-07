package neolore

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lorebird.dev/lorekit/internal/lorekit"
)

func TestDraftEditorSeparatorRoundTrip(t *testing.T) {
	raw := []byte((lorekit.Mail{
		From: "A <a@b>", To: "C <c@d>", Subject: "draft", MessageID: "<draft@id>",
		BodyText: "first\n---\nlast\n", Headers: map[string]string{},
	}).ToRFC2822())
	edited, err := draftForEditor(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(edited, []byte("\n---\nfirst")) {
		t.Fatalf("visible separator missing:\n%s", edited)
	}
	restored, err := draftFromEditor(edited)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, raw) {
		t.Fatalf("round trip changed draft:\n got %q\nwant %q", restored, raw)
	}
}

func TestDraftEditorRejectsMissingSeparator(t *testing.T) {
	if _, err := draftFromEditor([]byte("From: A <a@b>\n\nbody")); err == nil || !strings.Contains(err.Error(), "---") {
		t.Fatalf("missing separator error = %v", err)
	}
}

func TestInvalidEditorContentsPreserveDraft(t *testing.T) {
	path, err := lorekit.SaveDraft(filepath.Join(t.TempDir(), "Drafts"), "<draft@id>", []byte((lorekit.Mail{
		From: "A <a@b>", To: "C <c@d>", Subject: "original", MessageID: "<draft@id>",
		BodyText: "body", Headers: map[string]string{},
	}).ToRFC2822()))
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	editPath := filepath.Join(t.TempDir(), "edited")
	if err := os.WriteFile(editPath, []byte("not a valid header\n---\nbody"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := finishDraftEditor(path, editPath, nil); err == nil {
		t.Fatal("invalid edited draft was accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, original) {
		t.Fatal("invalid edit replaced the saved draft")
	}
}
