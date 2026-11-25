package lorekit

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestToggleGlyph(t *testing.T) {
	tests := []struct {
		name   string
		glyphs string
		glyph  rune
		want   string
	}{
		{"empty adds", "", '!', "!"},
		{"appends in order", "!", 'T', "!T"},
		{"removes middle", "!T?", 'T', "!?"},
		{"removes first", "!T", '!', "T"},
		{"removes last", "!T", 'T', "!"},
		{"toggling off empties", "!", '!', ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := ToggleGlyph(test.glyphs, test.glyph); got != test.want {
				t.Fatalf("ToggleGlyph(%q, %q) = %q, want %q", test.glyphs, test.glyph, got, test.want)
			}
		})
	}
	if got := ToggleGlyph(ToggleGlyph("!T", '?'), '?'); got != "!T" {
		t.Fatalf("round trip = %q", got)
	}
}

func TestHasGlyph(t *testing.T) {
	if !HasGlyph("!T", 'T') || HasGlyph("!T", '?') {
		t.Fatal("HasGlyph result")
	}
	if HasGlyph("", '!') {
		t.Fatal("empty tag string reports a glyph")
	}
}

func TestTagsRoundTrip(t *testing.T) {
	maildir := t.TempDir()
	ctx := context.Background()
	db, err := OpenTags(maildir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if path := TagsPath(maildir); path != filepath.Join(maildir, StateDirName, "tags.db") {
		t.Fatalf("tags path = %q", path)
	}
	if TagsPath(maildir) == IndexPath(maildir) {
		t.Fatal("tags share the index database")
	}
	empty, err := LoadTags(ctx, db)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty tags = %v err=%v", empty, err)
	}
	for id, glyphs := range map[string]string{"one@example": "!T", "two@example": "?"} {
		if err := SetTags(ctx, db, id, glyphs); err != nil {
			t.Fatal(err)
		}
	}
	// Re-tagging replaces the row instead of appending a second one.
	if err := SetTags(ctx, db, "one@example", "!"); err != nil {
		t.Fatal(err)
	}
	if err := SetTags(ctx, db, "two@example", ""); err != nil {
		t.Fatal(err)
	}
	tags, err := LoadTags(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 1 || tags["one@example"] != "!" {
		t.Fatalf("tags = %v", tags)
	}
	if err := SetTags(ctx, db, "  ", "!"); err == nil {
		t.Fatal("empty Message-ID accepted")
	}

	// Tags are authored data: reopening keeps them, and they survive an index
	// database that was deleted and rebuilt.
	if err := SetTags(ctx, db, "one@example", "!T"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	index, err := OpenIndex(IndexPath(maildir))
	if err != nil {
		t.Fatal(err)
	}
	index.Close()
	reopened, err := OpenTags(maildir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	tags, err = LoadTags(ctx, reopened)
	if err != nil || tags["one@example"] != "!T" {
		t.Fatalf("tags after reopen = %v err=%v", tags, err)
	}
}

func TestOpenTagsRejectsNewerSchema(t *testing.T) {
	maildir := t.TempDir()
	db, err := OpenTags(maildir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version=99`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := OpenTags(maildir); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("error = %v", err)
	}
}
