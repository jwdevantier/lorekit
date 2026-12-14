package neolore

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

func actionModel(t *testing.T) Model {
	t.Helper()
	m := testModel(t)
	m.focus = mailPane
	profile := m.profiles[m.activeProfile]
	if err := os.MkdirAll(filepath.Join(profile.Maildir, "cur"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: Alice <alice@example>\nTo: list@example\nCc: Bob <bob@example>\nSubject: action\nDate: Thu, 01 Jan 2026 00:00:00 +0000\nMessage-ID: <root>\n\nbody\n")
	if err := os.WriteFile(filepath.Join(profile.Maildir, "cur", "stable:2,S"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	m.roots[0].Message.Filename = "cur/stable"
	m.rebuildRows()
	return m
}

func drafts(t *testing.T, m Model) []string {
	t.Helper()
	paths, err := lorekit.ListDrafts(filepath.Join(m.profiles[m.activeProfile].Maildir, "Drafts"))
	if err != nil {
		t.Fatal(err)
	}
	contents := make([]string, 0, len(paths))
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		contents = append(contents, string(raw))
	}
	return contents
}

// runCommand executes an asynchronous command and feeds its message back into
// the model, the way Bubble Tea does.
func runCommand(t *testing.T, m Model, cmd tea.Cmd) (Model, tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a command")
	}
	updated, next := m.Update(runCmd(t, cmd))
	return updated.(Model), next
}

func TestReplyActionsCreateDistinctDrafts(t *testing.T) {
	m := actionModel(t)
	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "r")
	if m.menu != "root" || len(m.menuPath) != 1 || m.menuPath[0] != "r" {
		t.Fatal("reply submenu did not open")
	}
	m, cmd := pressModel(t, m, "a")
	if cmd == nil || m.status != "reply all draft…" {
		t.Fatalf("reply-all did not start a draft: status=%q", m.status)
	}
	if len(drafts(t, m)) != 0 {
		t.Fatal("draft written synchronously in Update")
	}
	m, cmd = runCommand(t, m, cmd)
	if cmd == nil || m.loading || m.status != "editing reply all draft" {
		t.Fatalf("draft creation: status=%q loading=%v", m.status, m.loading)
	}
	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "r")
	m, cmd = pressModel(t, m, "s")
	if cmd == nil {
		t.Fatal("sender reply did not start a draft")
	}
	m, cmd = runCommand(t, m, cmd)
	if cmd == nil {
		t.Fatal("sender reply did not open an editor")
	}
	var all, direct bool
	for _, raw := range drafts(t, m) {
		if strings.Contains(raw, "Cc: list@example, Bob <bob@example>") {
			all = true
		}
		if strings.Contains(raw, "To: Alice <alice@example>") && !strings.Contains(raw, "Cc:") {
			direct = true
		}
		if !strings.Contains(raw, "In-Reply-To: <root>") {
			t.Errorf("reply missing parent: %s", raw)
		}
	}
	if !all || !direct {
		t.Fatalf("all=%v direct=%v", all, direct)
	}
}

func TestForwardActionAndReaderAction(t *testing.T) {
	m := actionModel(t)
	m.reader = &MessageReader{}
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "f")
	if cmd == nil || m.reader != nil {
		t.Fatal("forward from reader did not start a draft and close reader")
	}
	m, cmd = runCommand(t, m, cmd)
	if cmd == nil {
		t.Fatal("forward did not open an editor")
	}
	var forwarded bool
	for _, raw := range drafts(t, m) {
		if strings.Contains(raw, "Subject: Fwd: action") && strings.Contains(raw, "Begin forwarded message:") && strings.Contains(raw, "From: Alice <alice@example>") {
			forwarded = true
		}
	}
	if !forwarded {
		t.Fatal("forwarded draft not found")
	}
}

func TestMessageActionsHandleEmptySelection(t *testing.T) {
	m := NewModel(&Config{Profiles: map[string]lorekit.ResolvedProfile{}, Editor: []string{"true"}})
	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "r")
	m, cmd := pressModel(t, m, "a")
	if cmd == nil || m.menu != "" || m.status != errNoMessageSelected.Error() {
		t.Fatalf("menu=%q status=%q", m.menu, m.status)
	}
	m, _ = pressModel(t, m, "space")
	m, cmd = pressModel(t, m, "f")
	if cmd == nil || m.status != errNoMessageSelected.Error() {
		t.Fatalf("forward status=%q", m.status)
	}
}

func TestConfigurableLeader(t *testing.T) {
	m := actionModel(t)
	m.leader = "comma"
	m, _ = pressModel(t, m, "space")
	if m.menu != "" {
		t.Fatal("old leader still active")
	}
	m, _ = pressModel(t, m, ",")
	if m.menu != "root" {
		t.Fatal("configured leader did not open menu")
	}
}

func installReplyHook(t *testing.T, m *Model, body string) {
	t.Helper()
	runtime := lorekit.NewLuaRuntime(nil)
	source := `return {profiles={test={maildir=` + strconv.Quote(m.profiles[m.activeProfile].Maildir) + `}},on_reply=function(profile, parent, mail)
` + body + `
	end}`
	if err := runtime.Load(source); err != nil {
		t.Fatal(err)
	}
	m.config.Runtime = startTestLuaWorker(t, runtime)
}

func TestReplyRunsOnReplyHookBeforeSavingDraft(t *testing.T) {
	m := actionModel(t)
	installReplyHook(t, &m, `
		if parent.message_id ~= "root" then error("parent not passed: " .. tostring(parent.message_id)) end
		mail.body_text = mail.body_text .. "\nReviewed-by: Alice <alice@example>\n"
		mail.headers["X-Trailer"] = "yes"`)
	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "r")
	m, cmd := pressModel(t, m, "a")
	if cmd == nil {
		t.Fatal("reply-all did not start a draft")
	}
	m, _ = runCommand(t, m, cmd)
	raws := drafts(t, m)
	if len(raws) != 1 {
		t.Fatalf("drafts = %d, want 1", len(raws))
	}
	if !strings.Contains(raws[0], "Reviewed-by: Alice <alice@example>") || !strings.Contains(raws[0], "X-Trailer: yes") {
		t.Fatalf("on_reply changes missing from draft:\n%s", raws[0])
	}
}

func TestForwardDoesNotRunOnReplyHook(t *testing.T) {
	m := actionModel(t)
	installReplyHook(t, &m, `error("on_reply must not run for forwards")`)
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "f")
	if cmd == nil {
		t.Fatal("forward did not start a draft")
	}
	m, cmd = runCommand(t, m, cmd)
	if cmd == nil || len(drafts(t, m)) != 1 {
		t.Fatalf("forward failed: status=%q", m.status)
	}
}

func TestReplyHookErrorKeepsStatusAndWritesNoDraft(t *testing.T) {
	m := actionModel(t)
	installReplyHook(t, &m, `error("trailer helper failed")`)
	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "r")
	m, cmd := pressModel(t, m, "a")
	m, cmd = runCommand(t, m, cmd)
	if cmd != nil {
		t.Fatal("failing on_reply still opened an editor")
	}
	if !strings.Contains(m.status, "on_reply") || !strings.Contains(m.status, "trailer helper failed") {
		t.Fatalf("status = %q", m.status)
	}
	if len(drafts(t, m)) != 0 {
		t.Fatal("draft written despite hook failure")
	}
}
