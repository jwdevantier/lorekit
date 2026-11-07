package lorekit

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testIndexDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	dir := t.TempDir()
	for _, sub := range []string{"cur", "new", "tmp"} {
		_ = os.MkdirAll(filepath.Join(dir, sub), 0o755)
	}
	db, err := OpenIndex(IndexPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, dir
}
func writeTestMail(t *testing.T, dir, name, id, from, subject string, date time.Time) {
	t.Helper()
	raw := fmt.Sprintf("Message-ID: <%s>\r\nFrom: %s\r\nTo: List <list@example.com>\r\nList-Id: Test <test.example.com>\r\nSubject: %s\r\nDate: %s\r\nReferences: <parent@example> <parent@example>\r\nIn-Reply-To: <parent@example>\r\n\r\nbody for %s\r\n", id, from, subject, date.Format(time.RFC1123Z), subject)
	if err := os.WriteFile(filepath.Join(dir, name), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIndexSchemaIncrementAndBody(t *testing.T) {
	db, dir := testIndexDB(t)
	writeTestMail(t, dir, "new/hash", "a@example", "Alice <alice@example.com>", "hello", time.Now())
	n, err := IndexMaildir(context.Background(), db, dir, nil)
	if err != nil || n != 1 {
		t.Fatalf("first index: %d, %v", n, err)
	}
	n, err = IndexMaildir(context.Background(), db, dir, nil)
	if err != nil || n != 0 {
		t.Fatalf("reindex: %d, %v", n, err)
	}
	body, ok, err := LoadBody(context.Background(), db, "a@example")
	if err != nil || !ok || body != "body for hello\r\n" {
		t.Fatalf("body %q %v %v", body, ok, err)
	}
	var refs, listID string
	if err := db.QueryRow(`SELECT n.refs, f.list_id FROM mail_ndx n JOIN mail_fts f ON f.rowid=n.fts_rowid WHERE n.message_id='a@example'`).Scan(&refs, &listID); err != nil {
		t.Fatal(err)
	}
	if refs != "parent@example" || listID != "Test <test.example.com>" {
		t.Fatalf("refs=%q list=%q", refs, listID)
	}
	var version int
	_ = db.QueryRow(`PRAGMA user_version`).Scan(&version)
	if version != 3 {
		t.Fatalf("version %d", version)
	}
}

func TestIndexAcceptsInitialMboxEnvelope(t *testing.T) {
	db, dir := testIndexDB(t)
	raw := "From mboxrd@z Thu Jan  1 00:00:00 1970\nMessage-ID: <enveloped@example>\nFrom: A <a@example>\nSubject: first\nDate: Thu, 01 Jan 2026 00:00:00 +0000\n\nbody\n"
	if err := os.WriteFile(filepath.Join(dir, "new", "first"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	n, err := IndexMaildir(context.Background(), db, dir, nil)
	if err != nil || n != 1 {
		t.Fatalf("indexed=%d err=%v", n, err)
	}
}

func TestIndexDecodesLegacyCharsets(t *testing.T) {
	tests := []struct {
		name, charset, want string
		body                []byte
	}{
		{"iso-8859-1", "iso-8859-1", "café", []byte{'c', 'a', 'f', 0xe9}},
		{"gb2312", "gb2312", "测试", []byte{178, 226, 202, 212}},
		{"gbk", "gbk", "测试", []byte{178, 226, 202, 212}},
		{"iso-8859-15", "iso-8859-15", "€", []byte{0xa4}},
		{"iso-8859-4", "iso-8859-4", "legacy", []byte("legacy")},
		{"iso-8859-7", "iso-8859-7", "Α", []byte{0xc1}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db, dir := testIndexDB(t)
			id := test.name + "@example"
			header := fmt.Sprintf("Message-ID: <%s>\nFrom: A <a@example>\nSubject: charset\nDate: Thu, 01 Jan 2026 00:00:00 +0000\nContent-Type: text/plain; charset=%s\n\n", id, test.charset)
			raw := append([]byte(header), test.body...)
			raw = append(raw, '\n')
			if err := os.WriteFile(filepath.Join(dir, "new", test.name), raw, 0o644); err != nil {
				t.Fatal(err)
			}
			n, err := IndexMaildir(context.Background(), db, dir, nil)
			if err != nil || n != 1 {
				t.Fatalf("indexed=%d err=%v", n, err)
			}
			body, ok, err := LoadBody(context.Background(), db, id)
			if err != nil || !ok || body != test.want+"\n" {
				t.Fatalf("body=%q ok=%v err=%v", body, ok, err)
			}
		})
	}
}

func TestIndexSkipsFlagOnlyRename(t *testing.T) {
	db, dir := testIndexDB(t)
	writeTestMail(t, dir, "cur/stable:2,S", "a@example", "Alice <a@example.com>", "hello", time.Now())
	if _, err := IndexMaildir(context.Background(), db, dir, nil); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "cur/stable:2,S"), filepath.Join(dir, "cur/stable:2,RS")); err != nil {
		t.Fatal(err)
	}
	n, err := IndexMaildir(context.Background(), db, dir, nil)
	if err != nil || n != 0 {
		t.Fatalf("reindex: %d %v", n, err)
	}
}
