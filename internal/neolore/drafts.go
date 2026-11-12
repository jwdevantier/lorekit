package neolore

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

func (m Model) selectedDraftPath() (string, error) {
	if !m.showingDrafts || m.mailCursor < 0 || m.mailCursor >= len(m.rows) {
		return "", errNoMessageSelected
	}
	path := m.draftPaths[m.rows[m.mailCursor].Node]
	if path == "" {
		return "", errNoMessageSelected
	}
	return path, nil
}

func (m Model) editSelectedDraft() (tea.Model, tea.Cmd) {
	path, err := m.selectedDraftPath()
	m.menu = ""
	if err != nil {
		m.status = err.Error()
		return m, nil
	}
	m.status = "editing draft"
	return m, m.editor(path)
}

func (m Model) saveSelectedDraft() (tea.Model, tea.Cmd) {
	path, err := m.selectedDraftPath()
	m.menu = ""
	if err != nil {
		m.status = err.Error()
		return m, nil
	}
	m.status = "draft saved: " + path
	return m, nil
}

func (m Model) discardSelectedDraft() (tea.Model, tea.Cmd) {
	path, err := m.selectedDraftPath()
	m.menu = ""
	if err != nil {
		m.status = err.Error()
		return m, nil
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		m.status = "discard draft: " + err.Error()
		return m, nil
	}
	m.request++
	m.loading = true
	m.status = "draft discarded"
	return m, m.load(m.activeProfile, "", m.activeTitle, true, m.request)
}

func (m Model) sendSelectedDraft() (tea.Model, tea.Cmd) {
	path, err := m.selectedDraftPath()
	m.menu = ""
	if err != nil {
		m.status = err.Error()
		return m, nil
	}
	if m.config.Runtime == nil {
		m.status = "send: Lua runtime is unavailable"
		return m, nil
	}
	if m.loading {
		m.status = "another operation is already running"
		return m, nil
	}
	m.request++
	m.loading = true
	m.status = "sending draft"
	request := m.request
	runtime := m.config.Runtime
	profile := m.activeProfile
	return m, func() tea.Msg {
		err := sendDraft(path, profile, runtime)
		return draftSendFinishedMsg{request: request, path: path, err: err}
	}
}

func sendDraft(path, profile string, runtime *lorekit.LuaWorker) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	message, err := lorekit.MailFromRaw(raw)
	if err != nil {
		return err
	}
	_, ok, err := runtime.SendMail(profile, message)
	if err == nil && !ok {
		err = fmt.Errorf("delivery failed")
	}
	if err == nil {
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			err = fmt.Errorf("sent, but could not remove draft: %w", removeErr)
		}
	}
	return err
}
