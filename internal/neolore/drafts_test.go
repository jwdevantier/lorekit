package neolore

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"lorebird.dev/lorekit/internal/lorekit"
)

func draftActionModel(t *testing.T) (Model, string) {
	t.Helper()
	m := testModel(t)
	profile := m.profiles[m.activeProfile]
	path, err := lorekit.SaveDraft(filepath.Join(profile.Maildir, "Drafts"), "<draft@id>", []byte((lorekit.Mail{
		From: "Test <test@example>", To: "C <c@d>", Subject: "draft", MessageID: "<draft@id>",
		BodyText: "body", Headers: map[string]string{"X-Custom": "preserved"},
	}).ToRFC2822()))
	if err != nil {
		t.Fatal(err)
	}
	m.showingDrafts = true
	m.activeQuery = ""
	m.activeTitle = m.activeProfile + " / Drafts"
	m.focus = mailPane
	m.request++
	updated, _ := m.Update(m.load(m.activeProfile, "", m.activeTitle, true, m.request)())
	return updated.(Model), path
}

func installDraftSendHook(t *testing.T, m *Model, succeed bool) {
	t.Helper()
	runtime := lorekit.NewLuaRuntime(nil)
	result := "true"
	if !succeed {
		result = "false"
	}
	source := `return {profiles={test={maildir=` + strconv.Quote(m.profiles[m.activeProfile].Maildir) + `}},on_send=function(profile, mail)
		if mail.headers["X-Custom"] ~= "preserved" then error("custom header lost") end
		return ` + result + `
	end}`
	if err := runtime.Load(source); err != nil {
		t.Fatal(err)
	}
	m.config.Runtime = startTestLuaWorker(t, runtime)
}

func TestDraftMenuOnlyForSelectedDraft(t *testing.T) {
	m, _ := draftActionModel(t)
	m, _ = pressModel(t, m, "space")
	if m.menu != "draft" {
		t.Fatalf("menu = %q, want draft", m.menu)
	}
	content := m.renderWhichKey()
	for _, want := range []string{"send", "edit", "save as draft", "discard message"} {
		if !strings.Contains(content, want) {
			t.Errorf("draft menu missing %q", want)
		}
	}

	normal := testModel(t)
	normal, _ = pressModel(t, normal, "space")
	if normal.menu != "root" {
		t.Fatalf("normal view menu = %q", normal.menu)
	}
	empty := testModel(t)
	empty.showingDrafts = true
	empty.roots, empty.rows = nil, nil
	empty, _ = pressModel(t, empty, "space")
	if empty.menu != "root" {
		t.Fatalf("empty Drafts menu = %q", empty.menu)
	}
}

func TestEditorFinishSelectsDraftAndOpensMenu(t *testing.T) {
	m := testModel(t)
	profile := m.profiles[m.activeProfile]
	path, err := lorekit.SaveDraft(filepath.Join(profile.Maildir, "Drafts"), "<edited@id>", []byte((lorekit.Mail{
		From: "Test <test@example>", To: "C <c@d>", Subject: "edited", MessageID: "<edited@id>",
		BodyText: "body", Headers: map[string]string{},
	}).ToRFC2822()))
	if err != nil {
		t.Fatal(err)
	}
	updated, cmd := m.Update(editorFinishedMsg{path: path})
	m = updated.(Model)
	if cmd == nil || !m.showingDrafts {
		t.Fatal("successful edit did not reload Drafts")
	}
	updated, _ = m.Update(runCmd(t, cmd))
	m = updated.(Model)
	if m.menu != "draft" || len(m.rows) != 1 || m.draftPaths[m.rows[m.mailCursor].Node] != path {
		t.Fatalf("menu=%q cursor=%d paths=%v", m.menu, m.mailCursor, m.draftPaths)
	}
}

func TestDraftSaveAndDiscardActions(t *testing.T) {
	m, path := draftActionModel(t)
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "q")
	if cmd == nil || m.menu != "" {
		t.Fatal("save-as-draft did not close the menu and request a repaint")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("save-as-draft removed the draft")
	}

	m, _ = pressModel(t, m, "space")
	m, cmd = pressModel(t, m, "d")
	if cmd == nil || m.menu != "" {
		t.Fatal("discard did not reload Drafts")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("discard left draft in place: %v", err)
	}
	updated, _ := m.Update(runCmd(t, cmd))
	m = updated.(Model)
	if len(m.rows) != 0 {
		t.Fatal("discarded draft still appears")
	}
}

func TestDraftEditAction(t *testing.T) {
	m, _ := draftActionModel(t)
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "e")
	if cmd == nil || m.menu != "" {
		t.Fatal("edit did not open the editor")
	}
}

func TestSendDraftSuccess(t *testing.T) {
	m, path := draftActionModel(t)
	installDraftSendHook(t, &m, true)
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "s")
	if cmd == nil {
		t.Fatal("send returned no command")
	}
	msg := runCmdAs[draftSendFinishedMsg](t, cmd)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("successful send retained draft: %v", err)
	}
	updated, load := m.Update(msg)
	m = updated.(Model)
	if load == nil {
		t.Fatal("successful send did not reload Drafts")
	}
	updated, _ = m.Update(load())
	m = updated.(Model)
	if len(m.rows) != 0 || m.menu != "" {
		t.Fatal("sent draft remains selected")
	}
	sent, err := lorekit.ListDrafts(filepath.Join(m.profiles[m.activeProfile].Maildir, "Sent", "cur"))
	if err != nil || len(sent) != 1 {
		t.Fatalf("sent=%v err=%v", sent, err)
	}
	raw, err := os.ReadFile(sent[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"X-Mailer: neolore", "X-Custom: preserved"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("Sent message missing %q", want)
		}
	}
}

func TestInteractiveSHUsesScopedExecRequest(t *testing.T) {
	m, path := draftActionModel(t)
	runtime := lorekit.NewLuaRuntime(nil)
	source := `return {profiles={test={maildir=` + strconv.Quote(m.profiles[m.activeProfile].Maildir) + `}},on_send=function()
		local result = sh({"sh", "-c", "IFS= read -r secret; printf 'unlock prompt\\n' >&2; printf '%s' \"$secret\""}, {interactive=true})
		if not result.ok or result.stdout ~= "terminal secret" then error(result.stderr) end
		return true
	end}`
	if err := runtime.Load(source); err != nil {
		t.Fatal(err)
	}
	worker := startTestLuaWorker(t, runtime)
	done := make(chan error, 1)
	go func() { done <- sendDraft(path, m.activeProfile, worker) }()

	var request lorekit.ExecRequest
	select {
	case request = <-worker.ExecRequests():
	case err := <-done:
		t.Fatalf("send finished without an exec request: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for interactive exec request")
	}
	command := &interactiveExecCommand{command: request.Command}
	command.SetStdin(strings.NewReader("terminal secret\n"))
	var terminalStderr bytes.Buffer
	command.SetStderr(&terminalStderr)
	err := command.Run()
	request.Reply <- command.result(err)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("send did not resume after interactive exec result")
	}
	if terminalStderr.String() != "unlock prompt\n" {
		t.Fatalf("terminal stderr = %q", terminalStderr.String())
	}
}

func TestSendDraftFailureRetainsDraft(t *testing.T) {
	m, path := draftActionModel(t)
	installDraftSendHook(t, &m, false)
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "s")
	if cmd == nil {
		t.Fatal("send returned no command")
	}
	msg := runCmdAs[draftSendFinishedMsg](t, cmd)
	if msg.err == nil {
		t.Fatal("failed send returned no error")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("failed send removed draft")
	}
	updated, _ := m.Update(msg)
	m = updated.(Model)
	if m.menu != "draft" || !strings.Contains(m.status, "send:") {
		t.Fatalf("menu=%q status=%q", m.menu, m.status)
	}
}
