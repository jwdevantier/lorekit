package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"lorebird.dev/lorekit/internal/lorekit"
)

type testMessage struct {
	filename string
	raw      string
}

func makeTestMaildir(t *testing.T, messages []testMessage) string {
	t.Helper()
	dir := t.TempDir()
	for _, message := range messages {
		path := filepath.Join(dir, message.filename)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(message.raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db, err := lorekit.OpenIndex(lorekit.IndexPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lorekit.IndexMaildir(context.Background(), db, dir, nil); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return dir
}

func standardTestMaildir(t *testing.T) string {
	t.Helper()
	return makeTestMaildir(t, []testMessage{
		{filename: "new/arbitrary-root-name", raw: "Message-ID: <root@example>\nFrom: Alice <alice@example.com>\nDate: Thu, 02 Jan 2025 03:04:05 +0000\nSubject: [PATCH] target/ppc: fix test\n\nroot body\n"},
		{filename: "cur/first-reply:2,S", raw: "Message-ID: <first@example>\nFrom: Bob <bob@example.com>\nDate: Fri, 03 Jan 2025 04:05:06 +0000\nSubject: Re: [PATCH] target/ppc: fix test\nReferences: <root@example>\n\nfirst body\n"},
		{filename: "new/second-reply", raw: "Message-ID: <second@example>\nFrom: Carol <carol@example.com>\nDate: Sat, 04 Jan 2025 05:06:07 +0000\nSubject: Re: [PATCH] target/ppc: fix test\nReferences: <root@example>\n\nsecond body\n"},
		{filename: "new/unrelated", raw: "Message-ID: <unrelated@example>\nFrom: Dave <dave@example.com>\nDate: Sun, 05 Jan 2025 06:07:08 +0000\nSubject: another discussion\n\nunrelated body\n"},
	})
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestHelpAndValidation(t *testing.T) {
	code, stdout, stderr := runCLI(t)
	if code != 0 || !strings.Contains(stdout, "read") || !strings.Contains(stdout, "thread") || stderr != "" {
		t.Fatalf("root help: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, command := range []string{"read", "thread"} {
		code, stdout, stderr = runCLI(t, command, "--help")
		if code != 0 || !strings.Contains(stdout, "Usage: lorekit-mail "+command) || stderr != "" {
			t.Errorf("%s help: code=%d stdout=%q stderr=%q", command, code, stdout, stderr)
		}
	}
	for _, test := range []struct {
		name string
		args []string
		want string
	}{
		{name: "read maildir", args: []string{"read", "id@example"}, want: "--maildir is required"},
		{name: "read id", args: []string{"read", "--maildir", t.TempDir()}, want: "exactly one MESSAGE_ID"},
		{name: "thread maildir", args: []string{"thread", "id@example"}, want: "--maildir is required"},
		{name: "thread extra id", args: []string{"thread", "--maildir", t.TempDir(), "one", "two"}, want: "exactly one MESSAGE_ID"},
	} {
		t.Run(test.name, func(t *testing.T) {
			code, stdout, stderr := runCLI(t, test.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, test.want) {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestReadRawAndBodyByMessageID(t *testing.T) {
	dir := standardTestMaildir(t)
	code, stdout, stderr := runCLI(t, "read", "--maildir", dir, "<root@example>")
	if code != 0 || stderr != "" {
		t.Fatalf("raw read: code=%d stderr=%q", code, stderr)
	}
	wantRaw := "Message-ID: <root@example>\nFrom: Alice <alice@example.com>\nDate: Thu, 02 Jan 2025 03:04:05 +0000\nSubject: [PATCH] target/ppc: fix test\n\nroot body\n"
	if stdout != wantRaw {
		t.Fatalf("raw output changed:\n got %q\nwant %q", stdout, wantRaw)
	}

	code, stdout, stderr = runCLI(t, "read", "--maildir", dir, "--body", "first@example")
	if code != 0 || stdout != "first body\n" || stderr != "" {
		t.Fatalf("body read: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	code, stdout, stderr = runCLI(t, "read", "--maildir", dir, "missing@example")
	if code != 1 || stdout != "" || !strings.Contains(stderr, `message "missing@example" not found`) {
		t.Fatalf("missing read: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestThreadPlainAndNestedJSON(t *testing.T) {
	dir := standardTestMaildir(t)
	code, stdout, stderr := runCLI(t, "thread", "--maildir", dir, "<first@example>")
	if code != 0 || stderr != "" {
		t.Fatalf("plain thread: code=%d stderr=%q", code, stderr)
	}
	if got, want := stdout, "root@example\nfirst@example\nsecond@example\n"; got != want {
		t.Fatalf("plain thread:\n got %q\nwant %q", got, want)
	}

	code, stdout, stderr = runCLI(t, "thread", "--maildir", dir, "--json", "second@example")
	if code != 0 || stderr != "" {
		t.Fatalf("JSON thread: code=%d stderr=%q", code, stderr)
	}
	var root jsonThreadNode
	if err := json.Unmarshal([]byte(stdout), &root); err != nil {
		t.Fatalf("decode JSON: %v: %q", err, stdout)
	}
	if root.MessageID == nil || *root.MessageID != "root@example" || root.Subject == nil || *root.Subject != "[PATCH] target/ppc: fix test" ||
		root.From == nil || *root.From != "Alice <alice@example.com>" || root.Date == nil || *root.Date != "2025-01-02T03:04:05Z" {
		t.Fatalf("root metadata: %#v", root)
	}
	if len(root.Children) != 2 || root.Children[0].MessageID == nil || *root.Children[0].MessageID != "first@example" ||
		root.Children[1].MessageID == nil || *root.Children[1].MessageID != "second@example" {
		t.Fatalf("children: %#v", root.Children)
	}
	for i, child := range root.Children {
		if child.Children == nil || len(child.Children) != 0 {
			t.Errorf("child %d children must be a non-nil empty array: %#v", i, child.Children)
		}
	}
	if strings.Contains(stdout, "unrelated@example") {
		t.Fatalf("unrelated message included: %s", stdout)
	}
}

func TestThreadJSONPreservesGhostRoot(t *testing.T) {
	dir := makeTestMaildir(t, []testMessage{
		{filename: "new/one", raw: "Message-ID: <one@example>\nDate: Thu, 02 Jan 2025 03:04:05 +0000\nSubject: patch\nReferences: <missing@example>\n\none\n"},
		{filename: "new/two", raw: "Message-ID: <two@example>\nDate: Fri, 03 Jan 2025 03:04:05 +0000\nSubject: Re: patch\nReferences: <missing@example>\n\ntwo\n"},
	})
	code, stdout, stderr := runCLI(t, "thread", "--maildir", dir, "--json", "one@example")
	if code != 0 || stderr != "" {
		t.Fatalf("ghost thread: code=%d stderr=%q", code, stderr)
	}
	var root jsonThreadNode
	if err := json.Unmarshal([]byte(stdout), &root); err != nil {
		t.Fatal(err)
	}
	if root.MessageID != nil || root.Subject != nil || root.From != nil || root.Date != nil || len(root.Children) != 2 {
		t.Fatalf("ghost root: %#v", root)
	}
	got := []string{*root.Children[0].MessageID, *root.Children[1].MessageID}
	if !reflect.DeepEqual(got, []string{"one@example", "two@example"}) {
		t.Fatalf("ghost children: %v", got)
	}
}

func TestMissingIndexIsNotCreated(t *testing.T) {
	dir := t.TempDir()
	code, stdout, stderr := runCLI(t, "thread", "--maildir", dir, "id@example")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "open index") {
		t.Fatalf("missing index: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if _, err := os.Stat(lorekit.IndexPath(dir)); !os.IsNotExist(err) {
		t.Fatalf("index was created: %v", err)
	}
}
