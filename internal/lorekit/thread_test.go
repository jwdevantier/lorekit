package lorekit

import (
	"context"
	"testing"
	"time"
)

func TestJWZReferencesCyclesAndWholeThreadExpansion(t *testing.T) {
	messages := []ThreadMessage{
		{MessageID: "reply@example", References: []string{"root@example", "middle@example"}, Subject: "Re: patch", ReceivedTS: 30},
		{MessageID: "root@example", Subject: "patch", ReceivedTS: 10},
		{MessageID: "middle@example", References: []string{"root@example"}, Subject: "Re: patch", ReceivedTS: 20},
	}
	threads := ThreadMessages(messages)
	if len(threads) != 1 || threads[0].Message.MessageID != "root@example" {
		t.Fatalf("bad roots: %#v", threads)
	}
	middle := threads[0].Children[0]
	if middle.Message.MessageID != "middle@example" || middle.Children[0].Message.MessageID != "reply@example" {
		t.Fatal("References were not linked oldest-first")
	}
	expanded := ExpandThreads(threads, []string{"reply@example"})
	if len(expanded) != 1 || expanded[0] != threads[0] {
		t.Fatal("whole root thread not expanded")
	}

	cyclic := ThreadMessages([]ThreadMessage{
		{MessageID: "a", References: []string{"b"}, Subject: "a"},
		{MessageID: "b", References: []string{"a"}, Subject: "b"},
		{MessageID: "self", References: []string{"self"}, Subject: "self"},
	})
	if len(cyclic) == 0 {
		t.Fatal("cyclic input produced no stable output")
	}
}

func TestThreadCacheUsesDataVersion(t *testing.T) {
	db, dir := testIndexDB(t)
	writeTestMail(t, dir, "new/a", "a@example", "Alice <a@example.com>", "hello", testTime())
	if _, err := IndexMaildir(context.Background(), db, dir, nil); err != nil {
		t.Fatal(err)
	}
	cache := NewThreadCache()
	roots, err := cache.Threads(context.Background(), "p", db)
	if err != nil || len(roots) != 1 {
		t.Fatalf("%d %v", len(roots), err)
	}
	writeTestMail(t, dir, "new/b", "b@example", "Bob <b@example.com>", "other", testTime())
	if _, err := IndexMaildir(context.Background(), db, dir, nil); err != nil {
		t.Fatal(err)
	}
	oldRoot := roots[0]
	roots, err = cache.Threads(context.Background(), "p", db)
	if err != nil || len(roots) != 1 || roots[0] == oldRoot || len(roots[0].Children) != 2 {
		t.Fatalf("cache did not invalidate shared-parent thread: %#v %v", roots, err)
	}
}
func testTime() (t time.Time) { return time.Now() }
