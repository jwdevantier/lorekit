package neolore

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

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

// draftRequest is everything needed to build a reply or forward draft. It is
// captured on the Update goroutine and consumed by a tea.Cmd, which must not
// touch the Model.
type draftRequest struct {
	action  string
	label   string
	profile lorekit.ResolvedProfile
	message lorekit.ThreadMessage
	runtime *lorekit.LuaWorker
}

// draftCreatedMsg reports the outcome of a draft creation command.
type draftCreatedMsg struct {
	request int
	action  string
	path    string
	err     error
}

// buildDraft writes a reply or forward draft and returns its path. It runs on a
// tea.Cmd goroutine because on_reply submits a job to the Lua worker and waits
// for its reply; the Bubble Tea Update goroutine must never block on that reply.
func buildDraft(req draftRequest) (string, error) {
	profile := req.profile
	raw, err := lorekit.ReadRawMessage(profile.Maildir, req.message.Filename)
	if err != nil {
		return "", err
	}
	parent := raw.Mail
	parent.Date = raw.Headers["Date"]
	var draft lorekit.Mail
	switch req.action {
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
		return "", fmt.Errorf("unknown message action %q", req.action)
	}
	// Replies, not forwards, run the reply hook. It sees the pre-filled draft
	// before the file is written, so anything it adds (trailers, Cc changes,
	// body edits) is what the editor opens.
	if req.runtime != nil && strings.HasPrefix(req.action, "reply-") {
		honored, err := req.runtime.CallOnReply(req.label, parent, draft)
		if err != nil {
			return "", fmt.Errorf("on_reply: %w", err)
		}
		draft = honored
	}
	path, err := lorekit.SaveDraft(filepath.Join(profile.Maildir, "Drafts"), draft.DraftID(), []byte(draft.ToRFC2822()))
	if err != nil {
		return "", fmt.Errorf("save draft: %w", err)
	}
	return path, nil
}

// startDraftCreation launches draft creation asynchronously. Replies may run
// on_reply, and Lua calls are confined to tea.Cmd goroutines, so this cannot be
// done inline in Update.
func (m Model) startDraftCreation(action string) (tea.Model, tea.Cmd) {
	m.menu, m.reader = "", nil
	if m.loading {
		m.status = "another operation is already running"
		return m, nil
	}
	message, err := m.selectedMessage()
	if err != nil {
		m.status = err.Error()
		return m, nil
	}
	req := draftRequest{
		action:  action,
		label:   m.activeProfile,
		profile: m.profiles[m.activeProfile],
		message: *message,
	}
	if m.config != nil {
		req.runtime = m.config.Runtime
	}
	m.request++
	m.loading = true
	m.status = strings.ReplaceAll(action, "-", " ") + " draft…"
	request := m.request
	return m, func() tea.Msg {
		path, err := buildDraft(req)
		return draftCreatedMsg{request: request, action: action, path: path, err: err}
	}
}
