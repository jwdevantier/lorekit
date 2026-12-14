package neolore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lorebird.dev/lorekit/internal/lorekit"
)

func testNode(id, subject, from string, ts int64, refs ...string) *lorekit.ThreadNode {
	return &lorekit.ThreadNode{Message: &lorekit.ThreadMessage{MessageID: id, Subject: subject, From: from, ReceivedTS: ts, References: refs}}
}

func TestThreadSortModesAndCollapse(t *testing.T) {
	a := testNode("a", "A", "alice@example", 10)
	a.Children = []*lorekit.ThreadNode{testNode("a2", "Re: A", "bob@example", 30, "a")}
	b := testNode("b", "B", "carol@example", 20)
	c := testNode("c", "C", "dave@example", 15)
	roots := []*lorekit.ThreadNode{a, b, c}

	updated := sortedRoots(roots, SortLastReply)
	if updated[0] != a || updated[1] != b || updated[2] != c {
		t.Fatal("last-reply ordering")
	}
	started := sortedRoots(roots, SortRootDate)
	if started[0] != b || started[1] != c || started[2] != a {
		t.Fatal("root-date ordering")
	}
	reversed := flattenRootsOrdered(roots, SortLastReply, true, nil)
	if len(reversed) != 4 || reversed[0].Node != c || reversed[1].Node != b || reversed[2].Node != a {
		t.Fatalf("reverse ordering: %#v", reversed)
	}
	rows := flattenRoots(roots, SortLastReply, map[*lorekit.ThreadNode]bool{})
	if len(rows) != 4 || rows[0].Depth != 0 || rows[1].Depth != 1 || rows[0].LastReply != 30 || rows[1].Started != 30 {
		t.Fatalf("%#v", rows)
	}
	collapsed := flattenRoots(roots, SortLastReply, map[*lorekit.ThreadNode]bool{a: true})
	if len(collapsed) != 3 {
		t.Fatalf("collapsed rows=%d", len(collapsed))
	}
}

func TestReadThreadsLoadsSenderAndExpandsView(t *testing.T) {
	root := t.TempDir()
	for _, sub := range []string{"cur", "new", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	messages := map[string]string{
		"root":  "Message-ID: <root@example>\nFrom: Alice <alice@example>\nSubject: needle\nDate: Thu, 01 Jan 2026 00:00:00 +0000\n\nroot body\n",
		"child": "Message-ID: <child@example>\nFrom: Bob <bob@example>\nSubject: other\nReferences: <root@example>\nDate: Thu, 01 Jan 2026 01:00:00 +0000\n\nchild body\n",
	}
	for name, raw := range messages {
		if err := os.WriteFile(filepath.Join(root, "new", name), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db, err := lorekit.OpenIndex(lorekit.IndexPath(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if n, err := lorekit.IndexMaildir(context.Background(), db, root, nil); err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	roots, err := readThreads(db, "subject:needle")
	if err != nil || len(roots) != 1 || len(roots[0].Children) != 1 {
		t.Fatalf("roots=%d err=%v", len(roots), err)
	}
	if roots[0].Message.From != "Alice <alice@example>" || roots[0].Children[0].Message.From != "Bob <bob@example>" {
		t.Fatalf("senders not loaded: %#v", roots[0])
	}
	rows := flattenRoots(roots, SortLastReply, nil)
	if len(rows) != 2 {
		t.Fatal("whole thread was not expanded")
	}
}

func TestRelativeTime(t *testing.T) {
	now := time.Unix(1_000_000_000, 0)
	for age, want := range map[int64]string{0: "just now", 120: "2m ago", 7200: "2h ago", 3 * 86400: "3d ago", 14 * 86400: "2w ago"} {
		if got := relativeTime(now.Unix()-age, now); got != want {
			t.Errorf("age %d: %q want %q", age, got, want)
		}
	}
	if got := relativeTime(0, now); got != "unknown" {
		t.Fatal(got)
	}
}

func TestLoadDraftThreadsKeepsPaths(t *testing.T) {
	root := t.TempDir()
	mail := lorekit.Mail{From: "A <a@b>", To: "C <c@d>", Subject: "draft", MessageID: "<draft@id>", BodyText: "body", Headers: map[string]string{}}
	path, err := lorekit.SaveDraft(filepath.Join(root, "Drafts"), mail.DraftID(), []byte(mail.ToRFC2822()))
	if err != nil {
		t.Fatal(err)
	}
	roots, paths, err := loadDraftThreads(lorekit.ResolvedProfile{Maildir: root})
	if err != nil || len(roots) != 1 || paths[roots[0]] != path || firstSubject(roots[0]) != "draft" {
		t.Fatalf("roots=%d paths=%v err=%v", len(roots), paths, err)
	}
}

func TestSentFolderActivationAndRead(t *testing.T) {
	m := testModel(t)
	profile := m.profiles[m.activeProfile]
	sent := lorekit.Mail{
		From: "Test <test@example>", To: "C <c@d>", Subject: "delivered",
		Date: "Thu, 01 Jan 2026 00:00:00 +0000", MessageID: "<sent@id>",
		BodyText: "sent body", Headers: map[string]string{},
	}
	if _, err := lorekit.AppendSent(filepath.Join(profile.Maildir, lorekit.SentSubdir), []byte(sent.ToRFC2822())); err != nil {
		t.Fatal(err)
	}
	m.focus = sidebarPane
	for i, entry := range m.entries {
		if entry.kind == sentRow {
			m.sidebarCursor = i
			break
		}
	}
	updated, cmd := m.Update(keyMessage("enter"))
	m = updated.(Model)
	if cmd == nil || !m.showingSent || m.showingDrafts || m.activeTitle != "test / Sent" {
		t.Fatalf("Sent activation: title=%q sent=%v drafts=%v", m.activeTitle, m.showingSent, m.showingDrafts)
	}
	paths, err := lorekit.ListDrafts(filepath.Join(profile.Maildir, "Drafts"))
	if err != nil || len(paths) != 0 {
		t.Fatalf("selecting Sent created drafts: %v, %v", paths, err)
	}
	updated, _ = m.Update(runCmd(t, cmd))
	m = updated.(Model)
	if len(m.rows) != 1 || firstSubject(m.roots[0]) != "delivered" {
		t.Fatalf("Sent rows=%d roots=%v", len(m.rows), m.roots)
	}
	message := firstMessage(m.rows[0].Node)
	if message == nil || message.From != sent.From || message.Filename == "" {
		t.Fatalf("Sent message = %#v", message)
	}
	updated, cmd = pressModel(t, m, "enter")
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("opening Sent message returned no reader command")
	}
	loaded := runCmdAs[messageLoadedMsg](t, cmd)
	if loaded.err != nil {
		t.Fatal(loaded.err)
	}
	updated, _ = m.Update(loaded)
	m = updated.(Model)
	if m.reader == nil {
		t.Fatal("Sent message did not open in reader")
	}
}

func TestConfiguredMaildirThreads(t *testing.T) {
	root := os.Getenv("LOREKIT_MAILDIR")
	if root == "" {
		t.Skip("set LOREKIT_MAILDIR to exercise a real corpus")
	}
	started := time.Now()
	roots, err := loadProfileThreads(lorekit.ResolvedProfile{Maildir: root}, "")
	if err != nil {
		t.Fatal(err)
	}
	rows := flattenRoots(roots, SortLastReply, nil)
	if len(rows) == 0 || len(rows) < lorekit.CountMessages(roots) {
		t.Fatalf("roots=%d rows=%d messages=%d", len(roots), len(rows), lorekit.CountMessages(roots))
	}
	previous := int64(^uint64(0) >> 1)
	for _, row := range rows {
		if row.Depth == 0 {
			if row.LastReply > previous {
				t.Fatal("roots are not in descending last-reply order")
			}
			previous = row.LastReply
		}
	}
	t.Logf("loaded %d messages in %d threads (%d flattened rows) in %s", lorekit.CountMessages(roots), len(roots), len(rows), time.Since(started))
}

func ExampleSortMode() {
	fmt.Println(SortLastReply, SortRootDate)
	// Output: last reply root date
}
