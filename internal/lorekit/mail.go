package lorekit

import (
	"bytes"
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	gomail "github.com/emersion/go-message/mail"
)

type Mail struct {
	From, To, Cc, Bcc, Subject      string
	Date, MessageID                 string
	InReplyTo, References, BodyText string
	Headers                         map[string]string
}

const (
	DraftsSubdir = "Drafts"
	SentSubdir   = "Sent"
)

var messageSequence atomic.Uint64

func bareEmail(value string) string {
	if start := strings.LastIndex(value, "<"); start >= 0 {
		if end := strings.Index(value[start:], ">"); end >= 0 {
			return value[start+1 : start+end]
		}
	}
	return strings.TrimSpace(value)
}
func generateMessageID(sender string) string {
	email := bareEmail(sender)
	user, domain := "unknown", "localhost"
	if i := strings.LastIndex(email, "@"); i >= 0 {
		user, domain = email[:i], email[i+1:]
	}
	return fmt.Sprintf("<%s.%d-%s@%s>", time.Now().Format("20060102150405"),
		messageSequence.Add(1)-1, user, domain)
}
func wrapMessageID(id string) string {
	id = strings.Trim(strings.TrimSpace(id), "<>")
	return "<" + id + ">"
}
func wrapMessageIDs(ids string) string {
	parts := strings.Fields(ids)
	for i := range parts {
		parts[i] = wrapMessageID(parts[i])
	}
	return strings.Join(parts, " ")
}

func NewReply(parent Mail, profileName, profileEmail string) Mail {
	subject := parent.Subject
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = "Re: " + subject
	}
	refs := strings.TrimSpace(strings.TrimSpace(parent.References) + " " + strings.TrimSpace(parent.MessageID))
	var body strings.Builder
	body.WriteString("\n\nOn " + parent.Date + ", " + parent.From + " wrote:\n")
	for _, line := range strings.Split(strings.TrimSuffix(parent.BodyText, "\n"), "\n") {
		body.WriteString(">")
		if line != "" {
			body.WriteString(" " + line)
		}
		body.WriteString("\n")
	}
	return Mail{
		From: profileName + " <" + profileEmail + ">", To: parent.From,
		Cc: mergeRecipients(parent.To, parent.Cc, profileEmail, parent.From), Subject: subject,
		MessageID: generateMessageID(profileEmail), InReplyTo: parent.MessageID,
		References: refs, BodyText: body.String(), Headers: make(map[string]string),
	}
}
func mergeRecipients(to, cc, self, sender string) string {
	seen := map[string]struct{}{strings.ToLower(bareEmail(sender)): {}}
	out := make([]string, 0)
	for _, entry := range strings.Split(to+", "+cc, ", ") {
		entry = strings.TrimSpace(entry)
		if entry == "" || strings.Contains(entry, self) {
			continue
		}
		id := strings.ToLower(bareEmail(entry))
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, entry)
	}
	return strings.Join(out, ", ")
}

func (m Mail) ToRFC2822() string {
	var out strings.Builder
	date := strings.TrimSpace(m.Date)
	if date == "" {
		date = time.Now().Format(time.RFC1123Z)
	}
	id := strings.TrimSpace(m.MessageID)
	if id == "" {
		id = generateMessageID(m.From)
	}
	fmt.Fprintf(&out, "Date: %s\nFrom: %s\nTo: %s\n", date, m.From, m.To)
	if m.Cc != "" {
		fmt.Fprintf(&out, "Cc: %s\n", m.Cc)
	}
	if m.Bcc != "" {
		fmt.Fprintf(&out, "Bcc: %s\n", m.Bcc)
	}
	fmt.Fprintf(&out, "Subject: %s\nMessage-ID: %s\n", m.Subject, wrapMessageID(id))
	if m.InReplyTo != "" {
		fmt.Fprintf(&out, "In-Reply-To: %s\n", wrapMessageIDs(m.InReplyTo))
	}
	if m.References != "" {
		fmt.Fprintf(&out, "References: %s\n", wrapMessageIDs(m.References))
	}
	if _, ok := m.Headers["MIME-Version"]; !ok {
		out.WriteString("MIME-Version: 1.0\n")
	}
	if _, ok := m.Headers["Content-Type"]; !ok {
		out.WriteString("Content-Type: text/plain; charset=utf-8\n")
	}
	if _, ok := m.Headers["X-Mailer"]; !ok {
		out.WriteString("X-Mailer: neolore\n")
	}
	keys := make([]string, 0, len(m.Headers))
	for key := range m.Headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(&out, "%s: %s\n", key, m.Headers[key])
	}
	out.WriteString("\n")
	out.WriteString(m.BodyText)
	out.WriteString("\n")
	return out.String()
}

func MailFromRaw(raw []byte) (Mail, error) {
	msg, err := parseIndexedMessage(raw)
	if err != nil {
		return Mail{}, err
	}
	headerMessage, err := mail.ReadMessage(bytes.NewReader(stripMboxEnvelope(raw)))
	if err != nil {
		return Mail{}, err
	}
	headers := make(map[string]string)
	for name, values := range headerMessage.Header {
		switch name {
		case "Date", "From", "To", "Cc", "Bcc", "Subject", "Message-Id", "In-Reply-To", "References":
			continue
		}
		headers[name] = strings.Join(values, ", ")
	}
	return Mail{From: msg.From, To: msg.To, Cc: msg.Cc, Bcc: msg.Bcc, Subject: msg.Subject,
		Date: msg.Date, MessageID: msg.MessageID, InReplyTo: msg.InReplyTo, References: msg.References,
		BodyText: msg.Body, Headers: headers}, nil
}
func (m Mail) DraftID() string {
	if m.MessageID != "" {
		return m.MessageID
	}
	return generateMessageID(bareEmail(m.From))
}
func sanitizeID(id string) string {
	id = strings.Trim(strings.TrimSpace(id), "<>")
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, id)
}
func SaveDraft(path, id string, raw []byte) (string, error) {
	if err := os.MkdirAll(path, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(path, sanitizeID(id))
	tmp, err := os.CreateTemp(path, ".draft-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmpPath, dest); err != nil {
		return "", err
	}
	return dest, nil
}
func DeleteDraft(path, id string) error {
	err := os.Remove(filepath.Join(path, sanitizeID(id)))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func ListDrafts(path string) ([]string, error) {
	entries, err := os.ReadDir(path)
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	drafts := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Type().IsRegular() && !strings.HasPrefix(entry.Name(), ".") {
			drafts = append(drafts, filepath.Join(path, entry.Name()))
		}
	}
	sort.Strings(drafts)
	return drafts, nil
}

func CollectMailFiles(maildir string) ([]string, error) {
	files := make([]string, 0)
	for _, subdir := range []string{"cur", "new"} {
		root := filepath.Join(maildir, subdir)
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) && path == root {
					return nil
				}
				return err
			}
			if path != root && strings.HasPrefix(entry.Name(), ".") {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.Type().IsRegular() {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(files)
	return files, nil
}

func AppendSent(path string, raw []byte) (string, error) {
	if err := ensureMaildir(path); err != nil {
		return "", err
	}
	hostname, _ := os.Hostname()
	name := fmt.Sprintf("%d.%d_%d.%s", time.Now().Unix(), messageSequence.Add(1), os.Getpid(), hostname)
	tmp := filepath.Join(path, "tmp", name)
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return "", err
	}
	dest := filepath.Join(path, "cur", name+":2,S")
	return dest, os.Rename(tmp, dest)
}
func Envelope(m Mail) (string, []string, error) {
	from := bareEmail(m.From)
	if _, err := mail.ParseAddress(from); err != nil {
		return "", nil, err
	}
	seen := make(map[string]struct{})
	recipients := make([]string, 0)
	for _, list := range []string{m.To, m.Cc, m.Bcc} {
		addresses, err := mail.ParseAddressList(list)
		if err != nil && strings.TrimSpace(list) != "" {
			return "", nil, err
		}
		for _, address := range addresses {
			if _, ok := seen[address.Address]; !ok {
				seen[address.Address] = struct{}{}
				recipients = append(recipients, address.Address)
			}
		}
	}
	return from, recipients, nil
}

// EnvelopeFromRaw extracts the SMTP envelope directly from RFC 2822 headers.
// Unlike MailFromRaw it does not parse a body, so header-only or malformed-body
// messages can still be sent. Bcc recipients are included.
func EnvelopeFromRaw(raw []byte) (string, []string, error) {
	msg, err := gomail.CreateReader(bytes.NewReader(stripMboxEnvelope(raw)))
	if msg == nil {
		return "", nil, err
	}
	defer msg.Close()
	m := Mail{Headers: map[string]string{}}
	if from, _ := msg.Header.AddressList("From"); len(from) > 0 {
		m.From = formatAddresses(from[:1])
	}
	to, _ := msg.Header.AddressList("To")
	m.To = formatAddresses(to)
	cc, _ := msg.Header.AddressList("Cc")
	m.Cc = formatAddresses(cc)
	bcc, _ := msg.Header.AddressList("Bcc")
	m.Bcc = formatAddresses(bcc)
	return Envelope(m)
}
