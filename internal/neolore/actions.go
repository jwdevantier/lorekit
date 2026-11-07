package neolore

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"lorebird.dev/lorekit/internal/lorekit"
)

var errNoMessageSelected = errors.New("no message selected")

func (m Model) selectedMessage() (*lorekit.ThreadMessage, error) {
	if m.mailCursor < 0 || m.mailCursor >= len(m.rows) {
		return nil, errNoMessageSelected
	}
	message := firstMessage(m.rows[m.mailCursor].Node)
	if message == nil || message.Filename == "" {
		return nil, errNoMessageSelected
	}
	return message, nil
}

func (m Model) messageActionDraft(action string) (string, error) {
	message, err := m.selectedMessage()
	if err != nil {
		return "", err
	}
	profile := m.profiles[m.activeProfile]
	raw, err := lorekit.ReadRawMessage(profile.Maildir, message.Filename)
	if err != nil {
		return "", err
	}
	parent := raw.Mail
	parent.Date = raw.Headers["Date"]
	var draft lorekit.Mail
	switch action {
	case "reply-all":
		draft = lorekit.NewReply(parent, profile.Name, profile.Email)
	case "reply-sender":
		draft = lorekit.NewReply(parent, profile.Name, profile.Email)
		draft.Cc = ""
	case "forward":
		subject := parent.Subject
		if !strings.HasPrefix(strings.ToLower(subject), "fwd:") {
			subject = "Fwd: " + subject
		}
		body := fmt.Sprintf("\n\nBegin forwarded message:\n\nFrom: %s\nDate: %s\nSubject: %s\nTo: %s\n\n%s", parent.From, parent.Date, parent.Subject, parent.To, parent.BodyText)
		draft = lorekit.Mail{From: profile.Name + " <" + profile.Email + ">", Subject: subject, BodyText: body, Headers: make(map[string]string)}
	default:
		return "", fmt.Errorf("unknown message action %q", action)
	}
	path, err := lorekit.SaveDraft(filepath.Join(profile.Maildir, "Drafts"), draft.DraftID(), []byte(draft.ToRFC2822()))
	if err != nil {
		return "", fmt.Errorf("save draft: %w", err)
	}
	return path, nil
}
