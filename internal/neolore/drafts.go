package neolore

import (
	"fmt"
	"io"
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
	command := &draftSendCommand{path: path, profile: m.activeProfile, runtime: m.config.Runtime}
	return m, tea.Exec(command, func(err error) tea.Msg {
		return draftSendFinishedMsg{request: request, path: path, err: err}
	})
}

// draftSendCommand runs the complete send lifecycle with Bubble Tea's terminal
// released. In particular, an SMTP password thunk may invoke gopass/GPG, whose
// pinentry program needs to open the controlling TTY. tea.Exec restores the
// alternate screen and input handling after Run returns.
type draftSendCommand struct {
	path    string
	profile string
	runtime *lorekit.LuaRuntime
	stdin   io.Reader
	stderr  io.Writer
}

func (c *draftSendCommand) Run() error {
	return c.runtime.RunWithTerminal(lorekit.Terminal{Stdin: c.stdin, Stderr: c.stderr}, c.run)
}

func (c *draftSendCommand) run() error {
	raw, err := os.ReadFile(c.path)
	if err != nil {
		return err
	}
	message, err := lorekit.MailFromRaw(raw)
	if err != nil {
		return err
	}
	_, ok, err := c.runtime.SendMail(c.profile, message)
	if err == nil && !ok {
		err = fmt.Errorf("delivery failed")
	}
	if err == nil {
		if removeErr := os.Remove(c.path); removeErr != nil && !os.IsNotExist(removeErr) {
			err = fmt.Errorf("sent, but could not remove draft: %w", removeErr)
		}
	}
	return err
}

// Interactive sh() commands receive terminal stdin and stderr. Their stdout
// stays captured so gopass can return a password without displaying it.
func (c *draftSendCommand) SetStdin(stdin io.Reader)   { c.stdin = stdin }
func (*draftSendCommand) SetStdout(io.Writer)          {}
func (c *draftSendCommand) SetStderr(stderr io.Writer) { c.stderr = stderr }
