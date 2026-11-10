package lorekit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadRawMessageResolvesMaildirFlags(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "cur"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From mboxrd@z Thu Jan  1 00:00:00 1970\nFrom: =?utf-8?q?Markku_Ahvenj=C3=A4rvi?= <mankku@gmail.com>\nTo: Bob <bob@example>\nSubject: =?utf-8?q?garbled_=E2=9C=93_subject?=\nDate: Thu, 01 Jan 2026 00:00:00 +0000\nMessage-ID: <reader@example>\nX-Custom: retained\n\nbody\n> quoted\n")
	path := filepath.Join(root, "cur", "stable:2,RS")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	message, err := ReadRawMessage(root, "cur/stable")
	if err != nil {
		t.Fatal(err)
	}
	if message.Filename != path || message.Mail.From != "Markku Ahvenjärvi <mankku@gmail.com>" || message.Headers["From"] != "Markku Ahvenjärvi <mankku@gmail.com>" || message.Mail.Subject != "garbled ✓ subject" || message.Headers["Subject"] != "garbled ✓ subject" || message.Headers["X-Custom"] != "retained" || message.Mail.BodyText != "body\n> quoted\n" {
		t.Fatalf("%#v", message)
	}
}

func TestReadRawMessageRejectsTraversal(t *testing.T) {
	if _, err := ReadRawMessage(t.TempDir(), "../outside"); err == nil {
		t.Fatal("path traversal accepted")
	}
}
