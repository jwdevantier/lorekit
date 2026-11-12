package lorekit

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	_ "github.com/emersion/go-message/charset"
	gomail "github.com/emersion/go-message/mail"
	_ "modernc.org/sqlite"
)

const SchemaVersion = 3

const schemaSQL = `
CREATE TABLE IF NOT EXISTS mail_ndx (
    message_id TEXT PRIMARY KEY,
    refs TEXT,
    subject TEXT,
    from_addr TEXT,
    date TEXT,
    received_ts INTEGER,
    filename TEXT NOT NULL UNIQUE,
    to_addr TEXT,
    cc_addr TEXT,
    in_reply_to TEXT,
    fts_rowid INTEGER
);
CREATE INDEX IF NOT EXISTS idx_mail_ndx_received_ts ON mail_ndx(received_ts);
CREATE VIRTUAL TABLE IF NOT EXISTS mail_fts USING fts5(
    message_id, date, "from", subject, "to", cc, list_id, body
);
`

func OpenIndex(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`PRAGMA mmap_size=2147483648`); err != nil {
		db.Close()
		return nil, err
	}
	if err := InitSchema(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// OpenIndexReadOnly opens an existing index without creating or modifying it.
func OpenIndexReadOnly(path string) (*sql.DB, error) {
	u := &url.URL{Scheme: "file", Path: path}
	query := u.Query()
	query.Set("mode", "ro")
	u.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func InitSchema(db *sql.DB) error {
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version < SchemaVersion {
		var exists int
		if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='mail_ndx'`).Scan(&exists); err != nil {
			return err
		}
		if exists != 0 {
			if _, err := db.Exec(`DROP TABLE mail_ndx; DROP TABLE IF EXISTS mail_fts`); err != nil {
				return err
			}
		}
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		return err
	}
	_, err := db.Exec(fmt.Sprintf(`PRAGMA user_version=%d`, SchemaVersion))
	return err
}

func MessageCount(db *sql.DB) (int, error) {
	var n int
	err := db.QueryRow(`SELECT count(*) FROM mail_ndx`).Scan(&n)
	return n, err
}

type IndexProgress func(scanned, total int)

func IndexMaildir(ctx context.Context, db *sql.DB, maildir string, progress IndexProgress) (int, error) {
	if _, err := db.Exec(`PRAGMA synchronous=NORMAL`); err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	indexed := make(map[string]struct{})
	rows, err := tx.QueryContext(ctx, `SELECT filename FROM mail_ndx`)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return 0, err
		}
		indexed[name] = struct{}{}
	}
	if err := rows.Close(); err != nil {
		return 0, err
	}

	paths := make([]string, 0)
	for _, subdir := range []string{"cur", "new"} {
		root := filepath.Join(maildir, subdir)
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || path == root {
				return nil
			}
			if strings.HasPrefix(entry.Name(), ".") {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.Type().IsRegular() {
				paths = append(paths, path)
			}
			return nil
		})
	}

	fts, err := tx.PrepareContext(ctx, `INSERT INTO mail_fts
		(message_id,date,"from",subject,"to",cc,list_id,body) VALUES (?,?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer fts.Close()
	ndx, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO mail_ndx
		(message_id,refs,subject,from_addr,date,received_ts,filename,to_addr,cc_addr,in_reply_to,fts_rowid)
		VALUES (?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return 0, err
	}
	defer ndx.Close()

	inserted := 0
	for i, path := range paths {
		if progress != nil && ((i+1)%500 == 0 || i+1 == len(paths)) {
			progress(i+1, len(paths))
		}
		base := strings.Split(filepath.Base(path), ":2")[0]
		rel, err := filepath.Rel(maildir, filepath.Join(filepath.Dir(path), base))
		if err != nil || indexedContains(indexed, rel) {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		msg, err := parseIndexedMessage(raw)
		if err != nil || msg.MessageID == "" {
			continue
		}
		ftsResult, err := fts.ExecContext(ctx, msg.MessageID, nullable(msg.Date), nullable(msg.From),
			nullable(msg.Subject), nullable(msg.To), nullable(msg.Cc), nullable(msg.ListID), nullable(msg.Body))
		if err != nil {
			return inserted, err
		}
		ftsRowID, err := ftsResult.LastInsertId()
		if err != nil {
			return inserted, err
		}
		result, err := ndx.ExecContext(ctx, msg.MessageID, msg.References, nullable(msg.Subject), nullable(msg.From),
			nullable(msg.Date), msg.ReceivedTS, rel, nullable(msg.To), nullable(msg.Cc), nullable(msg.InReplyTo), ftsRowID)
		if err != nil {
			return inserted, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return inserted, err
		}
		if n == 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM mail_fts WHERE rowid=?`, ftsRowID); err != nil {
				return inserted, err
			}
			continue
		}
		inserted++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}

func indexedContains(set map[string]struct{}, key string) bool {
	_, ok := set[key]
	return ok
}
func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type IndexedMessage struct {
	MessageID, References, Subject, From, To, Cc, Bcc, ListID string
	InReplyTo, Date, Body                                     string
	ReceivedTS                                                int64
}

func parseIndexedMessage(raw []byte) (IndexedMessage, error) {
	raw = stripMboxEnvelope(raw)
	var out IndexedMessage
	msg, err := gomail.CreateReader(bytes.NewReader(raw))
	if msg == nil {
		return out, err
	}
	defer msg.Close()
	out.MessageID = lastMessageID(&msg.Header)
	out.Subject, _ = msg.Header.Text("Subject")
	out.ListID = strings.TrimSpace(msg.Header.Get("List-Id"))
	out.References = strings.Join(extractIDs(msg.Header.Get("References")), " ")
	irt := extractIDs(msg.Header.Get("In-Reply-To"))
	if len(irt) > 0 {
		out.InReplyTo = irt[len(irt)-1]
	}
	from, _ := msg.Header.AddressList("From")
	if len(from) > 0 {
		out.From = formatAddresses(from[:1])
	}
	to, _ := msg.Header.AddressList("To")
	out.To = formatAddresses(to)
	cc, _ := msg.Header.AddressList("Cc")
	out.Cc = formatAddresses(cc)
	bcc, _ := msg.Header.AddressList("Bcc")
	out.Bcc = formatAddresses(bcc)
	part, err := msg.NextPart()
	if err != nil {
		return out, err
	}
	body, err := io.ReadAll(part.Body)
	if err != nil {
		return out, err
	}
	out.Body = string(body)

	var dateTS int64
	if date, err := msg.Header.Date(); err == nil {
		out.Date = date.Format(time.RFC3339)
		dateTS = date.Unix()
	}
	receivedTS := parseReceivedTS(msg.Header.Get("Received"))
	if receivedTS > 946684800 {
		out.ReceivedTS = receivedTS
	} else if dateTS > 946684800 {
		out.ReceivedTS = dateTS
	} else {
		out.ReceivedTS = receivedTS
	}
	return out, nil
}

func cleanMessageID(id string) string {
	return strings.Trim(strings.TrimSpace(id), "<>")
}
func lastMessageID(header *gomail.Header) string {
	values := header.Values("Message-ID")
	if len(values) == 0 {
		return ""
	}
	return cleanMessageID(values[len(values)-1])
}
func extractIDs(value string) []string {
	seen := make(map[string]struct{})
	ids := make([]string, 0)
	for {
		start := strings.IndexByte(value, '<')
		if start < 0 {
			break
		}
		value = value[start+1:]
		end := strings.IndexByte(value, '>')
		if end < 0 {
			break
		}
		id := value[:end]
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
		value = value[end+1:]
	}
	return ids
}
func formatAddresses(addresses []*mail.Address) string {
	parts := make([]string, len(addresses))
	for i, address := range addresses {
		// Match mail-parser/Lorebird's human-oriented stored representation.
		// net/mail.Address.String unnecessarily quotes simple display names and
		// brackets bare addresses, which makes compose round-trips differ.
		if address.Name == "" {
			parts[i] = address.Address
		} else if strings.IndexFunc(address.Name, func(r rune) bool {
			return !(unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) || strings.ContainsRune("._-'", r))
		}) < 0 {
			parts[i] = address.Name + " <" + address.Address + ">"
		} else {
			parts[i] = address.String()
		}
	}
	return strings.Join(parts, ", ")
}
func parseReceivedTS(header string) int64 {
	if i := strings.LastIndex(header, ";"); i >= 0 {
		header = header[i+1:]
	}
	if date, err := mail.ParseDate(strings.TrimSpace(header)); err == nil {
		return date.Unix()
	}
	return 0
}

func LoadMessagesByIDs(ctx context.Context, db *sql.DB, ids []string) ([]ThreadMessage, error) {
	if len(ids) == 0 {
		return []ThreadMessage{}, nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i], args[i] = "?", id
	}
	rows, err := db.QueryContext(ctx, `SELECT message_id,refs,subject,received_ts FROM mail_ndx
		WHERE message_id IN (`+strings.Join(placeholders, ",")+`) ORDER BY received_ts`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	messages := make([]ThreadMessage, 0, len(ids))
	for rows.Next() {
		var msg ThreadMessage
		var id, refs, subject sql.NullString
		if err := rows.Scan(&id, &refs, &subject, &msg.ReceivedTS); err != nil {
			return nil, err
		}
		msg.MessageID, msg.References, msg.Subject = id.String, strings.Fields(refs.String), subject.String
		messages = append(messages, msg)
	}
	return messages, rows.Err()
}

func LoadBody(ctx context.Context, db *sql.DB, messageID string) (string, bool, error) {
	var body sql.NullString
	err := db.QueryRowContext(ctx, `SELECT body FROM mail_fts WHERE rowid=
		(SELECT fts_rowid FROM mail_ndx WHERE message_id=?)`, messageID).Scan(&body)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return body.String, body.Valid, err
}
