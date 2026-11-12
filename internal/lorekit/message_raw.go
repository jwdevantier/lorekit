package lorekit

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"mime"
	"net/mail"
	"os"
	"path/filepath"
	"strings"

	gomessage "github.com/emersion/go-message"
)

type RawMessage struct {
	Mail     Mail
	Headers  map[string]string
	Filename string
	Raw      []byte
}

// ReadRawMessage resolves a stable indexed filename to its current maildir
// variant and parses headers/body only for the selected message.
func ReadRawMessage(maildir, filename string) (RawMessage, error) {
	path, raw, err := readRawBytes(maildir, filename)
	if err != nil {
		return RawMessage{}, err
	}
	parsed, err := MailFromRaw(raw)
	if err != nil {
		return RawMessage{}, fmt.Errorf("parse %s: %w", path, err)
	}
	headerMessage, err := mail.ReadMessage(bytes.NewReader(stripMboxEnvelope(raw)))
	if err != nil {
		return RawMessage{}, fmt.Errorf("parse headers %s: %w", path, err)
	}
	headers := make(map[string]string, len(headerMessage.Header))
	for name, values := range headerMessage.Header {
		headers[name] = decodeHeaderText(strings.Join(values, ", "))
	}
	return RawMessage{Mail: parsed, Headers: headers, Filename: path, Raw: raw}, nil
}

// ReadRawMessageByID resolves an indexed Message-ID and reads its current
// maildir file without changing the index or maildir.
func ReadRawMessageByID(ctx context.Context, db *sql.DB, maildir, messageID string) (RawMessage, error) {
	id := cleanMessageID(messageID)
	var filename string
	err := db.QueryRowContext(ctx, `SELECT filename FROM mail_ndx WHERE message_id = ?`, id).Scan(&filename)
	if errors.Is(err, sql.ErrNoRows) {
		return RawMessage{}, fmt.Errorf("message %q not found", id)
	}
	if err != nil {
		return RawMessage{}, err
	}
	return ReadRawMessage(maildir, filename)
}

func decodeHeaderText(value string) string {
	decoded, err := (&mime.WordDecoder{CharsetReader: gomessage.CharsetReader}).DecodeHeader(value)
	if err != nil {
		return value
	}
	return decoded
}

func readRawBytes(maildir, filename string) (string, []byte, error) {
	clean := filepath.Clean(filename)
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", nil, fmt.Errorf("invalid indexed filename %q", filename)
	}
	full := filepath.Join(maildir, clean)
	if raw, err := os.ReadFile(full); err == nil {
		return full, raw, nil
	}
	base := filepath.Base(clean)
	for _, subdir := range []string{"cur", "new"} {
		dir := filepath.Join(maildir, subdir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.Type().IsRegular() && (name == base || strings.HasPrefix(name, base+":2,")) {
				path := filepath.Join(dir, name)
				raw, err := os.ReadFile(path)
				if err == nil {
					return path, raw, nil
				}
			}
		}
	}
	return "", nil, fmt.Errorf("message file %q not found under %s", filename, maildir)
}
