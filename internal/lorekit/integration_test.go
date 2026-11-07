package lorekit

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	gomail "github.com/emersion/go-message/mail"
)

type historicalSnapshot struct {
	Query                       string `json:"query"`
	ArchiveEntries              int    `json:"archive_entries"`
	UniqueMessages              int    `json:"unique_messages"`
	SortedMessageFilenameSHA256 string `json:"sorted_message_filename_sha256"`
}

func loadHistoricalSnapshot(t *testing.T) historicalSnapshot {
	t.Helper()
	data, err := os.ReadFile("testdata/historical_linux_mm.json")
	if err != nil {
		t.Fatal(err)
	}
	var snapshot historicalSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func sortedMaildirIDs(t *testing.T, maildir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(maildir, "new"))
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			ids = append(ids, entry.Name())
		}
	}
	sort.Strings(ids)
	return ids
}

func filenameDigest(ids []string) string {
	hash := sha256.Sum256([]byte(strings.Join(ids, "\n") + "\n"))
	return hex.EncodeToString(hash[:])
}

// TestLiveHistoricalLinuxMM is intentionally opt-in: it contacts lore and
// asserts a checked-in historical snapshot. Run through workflows/integration.lua.
func TestLiveHistoricalLinuxMM(t *testing.T) {
	if os.Getenv("LOREBIRD_LIVE") != "1" {
		t.Skip("set LOREBIRD_LIVE=1 to contact lore.kernel.org")
	}
	snapshot := loadHistoricalSnapshot(t)
	root := os.Getenv("LOREBIRD_TEST_DIR")
	if root == "" {
		root = t.TempDir()
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	fetcher := NewFetcher()
	started := time.Now()
	result, err := fetcher.FetchToMaildir(ctx, snapshot.Query, "", root)
	if err != nil {
		t.Fatal(err)
	}
	fetchDuration := time.Since(started)
	if result.TimedOut || result.TotalMessages != snapshot.ArchiveEntries || result.NewMessages != snapshot.UniqueMessages {
		t.Fatalf("snapshot changed or partial fetch: got %#v, want entries=%d unique=%d", result, snapshot.ArchiveEntries, snapshot.UniqueMessages)
	}
	ids := sortedMaildirIDs(t, root)
	if len(ids) != snapshot.UniqueMessages || filenameDigest(ids) != snapshot.SortedMessageFilenameSHA256 {
		t.Fatalf("message set differs from snapshot: files=%d digest=%s", len(ids), filenameDigest(ids))
	}

	// Verify each filename against the last Message-ID and ensure the complete
	// RFC message remains parseable after mbox transport handling.
	for _, name := range ids {
		raw, err := os.ReadFile(filepath.Join(root, "new", name))
		if err != nil {
			t.Fatal(err)
		}
		msg, err := gomail.CreateReader(strings.NewReader(string(stripMboxEnvelope(raw))))
		if msg == nil {
			t.Fatalf("%s: %v", name, err)
		}
		id := lastMessageID(&msg.Header)
		msg.Close()
		hash := sha1.Sum([]byte(id))
		if id == "" || name != hex.EncodeToString(hash[:]) {
			t.Fatalf("%s: bad Message-ID %q", name, id)
		}
	}
	t.Logf("historical fetch: %d entries, %d unique, %s", result.TotalMessages, result.NewMessages, fetchDuration)

	started = time.Now()
	repeat, err := fetcher.FetchToMaildir(ctx, snapshot.Query, "", root)
	if err != nil || repeat.NewMessages != 0 || repeat.TimedOut {
		t.Fatalf("repeat=%#v err=%v", repeat, err)
	}
	if got := len(sortedMaildirIDs(t, root)); got != snapshot.UniqueMessages {
		t.Fatalf("repeat changed file count to %d", got)
	}
	t.Logf("incremental overlap fetch: %d entries, 0 new, %s", repeat.TotalMessages, time.Since(started))

	db, err := OpenIndex(IndexPath(root))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	started = time.Now()
	indexed, err := IndexMaildir(ctx, db, root, nil)
	if err != nil || indexed != snapshot.UniqueMessages {
		t.Fatalf("indexed=%d err=%v", indexed, err)
	}
	indexDuration := time.Since(started)
	if n, err := IndexMaildir(ctx, db, root, nil); err != nil || n != 0 {
		t.Fatalf("reindex=%d err=%v", n, err)
	}
	if n, err := MessageCount(db); err != nil || n != snapshot.UniqueMessages {
		t.Fatalf("count=%d err=%v", n, err)
	}
	messages, err := LoadThreadMessages(ctx, db)
	if err != nil || len(messages) != snapshot.UniqueMessages {
		t.Fatalf("messages=%d err=%v", len(messages), err)
	}
	for _, message := range messages {
		if _, ok, err := LoadBody(ctx, db, message.MessageID); err != nil || !ok {
			t.Fatalf("body %q: ok=%v err=%v", message.MessageID, ok, err)
		}
	}
	started = time.Now()
	threads := ThreadMessages(messages)
	if CountMessages(threads) != snapshot.UniqueMessages {
		t.Fatal("threading lost messages")
	}
	threadDuration := time.Since(started)
	started = time.Now()
	matched, err := Search(ctx, db, requireQuery(t, "date:20y.."), time.Now(), snapshot.UniqueMessages+1)
	if err != nil || len(matched) != snapshot.UniqueMessages {
		t.Fatalf("search=%d err=%v", len(matched), err)
	}
	if expanded := ExpandThreads(threads, matched); CountMessages(expanded) != snapshot.UniqueMessages {
		t.Fatal("whole-thread expansion lost messages")
	}
	t.Logf("index=%s (reindex is a no-op), thread=%s, query=%s; roots=%d", indexDuration, threadDuration, time.Since(started), len(threads))

	if rustBinDir := os.Getenv("LOREBIRD_RUST_BIN_DIR"); rustBinDir != "" {
		runRustHeadToHead(t, rustBinDir, snapshot, ids)
	}
}

func runRustHeadToHead(t *testing.T, binDir string, snapshot historicalSnapshot, goIDs []string) {
	t.Helper()
	// Rust rejects an existing empty directory as an invalid maildir but
	// creates a nonexistent path, so use a fresh child for a fair cold fetch.
	root := filepath.Join(t.TempDir(), "maildir")
	command := exec.Command(filepath.Join(binDir, "lorefetch"), "--query", snapshot.Query, "--maildir", root)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Rust lorefetch: %v\n%s", err, output)
	}
	rustIDs := sortedMaildirIDs(t, root)
	if !reflect.DeepEqual(rustIDs, goIDs) {
		t.Fatalf("Rust/Go fetched different sets: rust=%d go=%d", len(rustIDs), len(goIDs))
	}
	command = exec.Command(filepath.Join(binDir, "maildir-index"), "--maildir", root, "--db", filepath.Join(root, ".lorebird.db"))
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Rust maildir-index: %v\n%s", err, output)
	}
	db, err := OpenIndex(filepath.Join(root, ".lorebird.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if n, err := MessageCount(db); err != nil || n != snapshot.UniqueMessages {
		t.Fatalf("Rust index count=%d err=%v", n, err)
	}
	t.Logf("Rust head-to-head: identical %d-message set and index count", len(rustIDs))
}

func BenchmarkHistoricalIndex(b *testing.B) {
	root := os.Getenv("LOREBIRD_CORPUS")
	if root == "" {
		b.Skip("set LOREBIRD_CORPUS to a fetched historical maildir")
	}
	for i := 0; i < b.N; i++ {
		dbPath := filepath.Join(b.TempDir(), "index.db")
		db, err := OpenIndex(dbPath)
		if err != nil {
			b.Fatal(err)
		}
		started := time.Now()
		n, err := IndexMaildir(context.Background(), db, root, nil)
		if err != nil || n == 0 {
			b.Fatalf("indexed=%d err=%v", n, err)
		}
		b.ReportMetric(float64(n)/time.Since(started).Seconds(), "messages/s")
		db.Close()
	}
}

func BenchmarkHistoricalQuery(b *testing.B) {
	root := os.Getenv("LOREBIRD_CORPUS")
	if root == "" {
		b.Skip("set LOREBIRD_CORPUS to a fetched historical maildir")
	}
	db, err := OpenIndex(IndexPath(root))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	expr, err := ParseQuery("date:20y..")
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ids, err := Search(context.Background(), db, expr, time.Now(), 1000)
		if err != nil || len(ids) == 0 {
			b.Fatalf("results=%d err=%v", len(ids), err)
		}
		b.ReportMetric(float64(len(ids)), "results")
	}
}

func BenchmarkHistoricalThread(b *testing.B) {
	root := os.Getenv("LOREBIRD_CORPUS")
	if root == "" {
		b.Skip("set LOREBIRD_CORPUS to a fetched historical maildir")
	}
	db, err := OpenIndex(IndexPath(root))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	messages, err := LoadThreadMessages(context.Background(), db)
	if err != nil || len(messages) == 0 {
		b.Fatalf("messages=%d err=%v", len(messages), err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		threads := ThreadMessages(messages)
		if CountMessages(threads) != len(messages) {
			b.Fatal("lost messages")
		}
		b.ReportMetric(float64(len(messages)), "messages")
	}
}
