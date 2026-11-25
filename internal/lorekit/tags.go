package lorekit

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Message tags are authored data, not derived data: they survive a rebuilt or
// discarded index. They therefore live in their own database next to
// index.db, and nothing here ever drops the table. The tag's identity is the
// glyph itself; colors and other presentation belong to the config, never to
// this table.
const TagsSchemaVersion = 1

const tagsSchemaSQL = `
CREATE TABLE IF NOT EXISTS mail_tag (
    message_id TEXT PRIMARY KEY,
    tags TEXT NOT NULL
);
`

// TagsPath is the tag database inside the maildir's private state directory.
func TagsPath(maildir string) string {
	return filepath.Join(StateDir(maildir), "tags.db")
}

// OpenTags opens or creates the tag database. Unlike the index there is no
// destructive version upgrade: a future schema change must ALTER, because
// dropping this table would discard the only copy of the user's tag data.
func OpenTags(maildir string) (*sql.DB, error) {
	path := TagsPath(maildir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	for _, pragma := range []string{`PRAGMA journal_mode=WAL`, `PRAGMA synchronous=NORMAL`, `PRAGMA busy_timeout=5000`} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err := InitTagsSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func InitTagsSchema(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > TagsSchemaVersion {
		return fmt.Errorf("tags database schema %d is newer than %d; upgrade lorekit", version, TagsSchemaVersion)
	}
	if _, err := db.Exec(tagsSchemaSQL); err != nil {
		return err
	}
	if version == TagsSchemaVersion {
		return nil
	}
	_, err := db.Exec(fmt.Sprintf(`PRAGMA user_version=%d`, TagsSchemaVersion))
	return err
}

// LoadTags reads every tag assignment with one query. The table only holds
// tagged messages, so the cost follows the number of tagged messages rather
// than the size of the maildir.
func LoadTags(ctx context.Context, db *sql.DB) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT message_id, tags FROM mail_tag`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := make(map[string]string)
	for rows.Next() {
		var id, glyphs string
		if err := rows.Scan(&id, &glyphs); err != nil {
			return nil, err
		}
		if glyphs == "" {
			continue
		}
		tags[id] = glyphs
	}
	return tags, rows.Err()
}

// SetTags stores the glyph string for one message. An empty string deletes the
// row so the table stays proportional to the number of tagged messages.
func SetTags(ctx context.Context, db *sql.DB, messageID, glyphs string) error {
	if strings.TrimSpace(messageID) == "" {
		return fmt.Errorf("tagging requires a Message-ID")
	}
	if glyphs == "" {
		_, err := db.ExecContext(ctx, `DELETE FROM mail_tag WHERE message_id=?`, messageID)
		return err
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO mail_tag (message_id, tags) VALUES (?,?)
		 ON CONFLICT(message_id) DO UPDATE SET tags=excluded.tags`, messageID, glyphs)
	return err
}

// ToggleGlyph adds or removes one glyph, preserving the order of the others.
func ToggleGlyph(glyphs string, glyph rune) string {
	runes := []rune(glyphs)
	for i, existing := range runes {
		if existing != glyph {
			continue
		}
		return string(append(runes[:i], runes[i+1:]...))
	}
	return string(append(runes, glyph))
}

// HasGlyph reports whether the glyph string already carries glyph.
func HasGlyph(glyphs string, glyph rune) bool {
	return strings.ContainsRune(glyphs, glyph)
}
