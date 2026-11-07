package lorekit

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateLayout(t *testing.T) {
	root := t.TempDir()
	if got := StateDir(root); got != filepath.Join(root, ".lorekit") {
		t.Fatal(got)
	}
	if got := IndexPath(root); got != filepath.Join(root, ".lorekit", "index.db") {
		t.Fatal(got)
	}
	if got := fetchCachePath(root); got != filepath.Join(root, ".lorekit", "fetch-cache.json") {
		t.Fatal(got)
	}

	cache := &fetchCache{seen: map[string]struct{}{"message": {}}, queries: map[string]queryState{"q": {LastDate: "2025-01-01"}}}
	if err := cache.save(root); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadFetchCache(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loaded.seen["message"]; !ok || loaded.queries["q"].LastDate != "2025-01-01" {
		t.Fatalf("cache not round-tripped: %#v", loaded)
	}
	if _, err := os.Stat(fetchCachePath(root)); err != nil {
		t.Fatal(err)
	}
}
