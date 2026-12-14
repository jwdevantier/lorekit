package neolore

import (
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

func startTestLuaWorker(t *testing.T, runtime *lorekit.LuaRuntime) *lorekit.LuaWorker {
	t.Helper()
	worker := lorekit.NewLuaWorker(runtime)
	t.Cleanup(worker.Close)
	return worker
}

func testModel(t *testing.T) Model {
	t.Helper()
	config := &Config{Profiles: map[string]lorekit.ResolvedProfile{
		"test": {Label: "test", Name: "Test", Email: "test@example", Maildir: t.TempDir(), Views: []lorekit.ViewConfig{{Label: "week", Query: "date:1w.."}}},
	}, Editor: []string{"true"}}
	m := NewModel(config)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 25})
	m = updated.(Model)
	root := testNode("root", "subject", "Alice <alice@example>", 10)
	root.Children = []*lorekit.ThreadNode{testNode("child", "Re: subject", "Bob <bob@example>", 30, "root")}
	updated, _ = m.Update(threadsLoadedMsg{request: 1, roots: []*lorekit.ThreadNode{root}})
	m = updated.(Model)
	m.now = func() time.Time { return time.Unix(100, 0) }
	return m
}

func keyMessage(text string) tea.KeyPressMsg {
	switch text {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace}
	case "ctrl+b":
		return tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}
	case "ctrl+d":
		return tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	case "ctrl+u":
		return tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	case "ctrl+h":
		return tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	return tea.KeyPressMsg{Code: []rune(text)[0], Text: text}
}

func pressModel(t *testing.T, m Model, key string) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(keyMessage(key))
	return updated.(Model), cmd
}

// runCmd executes cmd and returns the message it produces, flattening batches.
// Update batches a full-repaint request alongside real work whenever the frame
// layout changes, so tests must not assume a single command.
func runCmd(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		return msg
	}
	for _, sub := range batch {
		if m := runCmd(t, sub); m != nil {
			return m
		}
	}
	return nil
}

// runCmdAs runs cmd and asserts that the resulting message has type T.
func runCmdAs[T any](t *testing.T, cmd tea.Cmd) T {
	t.Helper()
	msg := runCmd(t, cmd)
	value, ok := msg.(T)
	if !ok {
		var zero T
		t.Fatalf("command message = %T, want %T", msg, zero)
	}
	return value
}

func TestModelSidebarSortingCollapseAndView(t *testing.T) {
	m := testModel(t)
	if len(m.entries) != 4 || len(m.rows) != 2 || m.sortMode != SortLastReply {
		t.Fatalf("entries=%d rows=%d roots=%d request=%d status=%q", len(m.entries), len(m.rows), len(m.roots), m.request, m.status)
	}
	m, _ = pressModel(t, m, "r")
	if m.sortMode != SortRootDate {
		t.Fatal("root sort key")
	}
	m, _ = pressModel(t, m, "u")
	if m.sortMode != SortLastReply {
		t.Fatal("updated sort key")
	}
	m, _ = pressModel(t, m, "ctrl+b")
	if m.sidebar || m.focus != mailPane {
		t.Fatal("sidebar did not toggle")
	}
	m, _ = pressModel(t, m, "ctrl+b")
	if !m.sidebar {
		t.Fatal("sidebar did not reopen")
	}
	m, _ = pressModel(t, m, "tab")
	if m.focus != sidebarPane {
		t.Fatal("tab did not focus sidebar")
	}
	m, _ = pressModel(t, m, "tab")
	m, _ = pressModel(t, m, "h")
	if len(m.rows) != 1 {
		t.Fatalf("collapse left %d rows", len(m.rows))
	}
	m, _ = pressModel(t, m, "l")
	if len(m.rows) != 2 {
		t.Fatal("expand failed")
	}
	m, _ = pressModel(t, m, "?")
	if !m.help || !strings.Contains(m.View().Content, "NEOLORE KEYS") {
		t.Fatal("help did not open")
	}
}

func TestKeyBarDescribesSearchAndFitsWidth(t *testing.T) {
	m := testModel(t)
	if bar := m.renderKeyBar(m.width); !strings.Contains(bar, "search") {
		t.Fatal("key bar does not describe search")
	}
	const narrow = 60
	if bar := m.renderKeyBar(narrow); lipgloss.Width(bar) != narrow {
		t.Fatalf("narrow key bar width=%d want %d", lipgloss.Width(bar), narrow)
	}
}

func TestWhichKeyIsBottomDockedAndFullWidth(t *testing.T) {
	m := testModel(t)
	m, _ = pressModel(t, m, "space")
	panel := m.renderWhichKey()
	if got := lipgloss.Width(panel); got != m.width {
		t.Fatalf("panel width=%d want %d", got, m.width)
	}
	content := m.View().Content
	lines := strings.Split(content, "\n")
	if len(lines) != m.height || !strings.Contains(lines[len(lines)-1], "SPC- neolore root") {
		t.Fatalf("which-key is not at the bottom: %d lines", len(lines))
	}
	statusIndex := strings.Index(content, m.status)
	menuIndex := strings.Index(content, "SPC- neolore root")
	if statusIndex < 0 || statusIndex > menuIndex {
		t.Fatal("status bar must remain above which-key")
	}
}

func TestBottomPanelHeightChangesForceFullRepaint(t *testing.T) {
	m := testModel(t)
	m, cmd := pressModel(t, m, "space")
	if cmd == nil {
		t.Fatal("opening the bottom menu did not request a full repaint")
	}
	m, cmd = pressModel(t, m, "esc")
	if cmd == nil {
		t.Fatal("closing the bottom menu did not request a full repaint")
	}
}

func TestWhichKeySortMenu(t *testing.T) {
	m := testModel(t)
	m, _ = pressModel(t, m, "space")
	if m.menu != "root" || !strings.Contains(m.View().Content, "sort") {
		t.Fatal("top-level which-key menu did not open")
	}
	m, _ = pressModel(t, m, "S")
	if m.menu != "root" || len(m.menuPath) != 1 || m.menuPath[0] != "S" {
		t.Fatal("sort submenu did not open")
	}
	content := m.View().Content
	for _, want := range []string{"by latest reply", "by first message", "reverse order"} {
		if !strings.Contains(content, want) {
			t.Errorf("sort menu missing %q", want)
		}
	}
	m, _ = pressModel(t, m, "f")
	if m.menu != "" || m.sortMode != SortRootDate {
		t.Fatal("first-message sort was not selected")
	}
	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "S")
	m, _ = pressModel(t, m, "r")
	if !m.reverse {
		t.Fatal("reverse sort was not selected")
	}
	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "S")
	m, _ = pressModel(t, m, "l")
	if m.sortMode != SortLastReply || !m.reverse {
		t.Fatal("latest-reply selection did not preserve reverse flag")
	}
}

func TestSidebarViewActivation(t *testing.T) {
	m := testModel(t)
	m.focus = sidebarPane
	m.sidebarCursor = 1
	m, cmd := pressModel(t, m, "enter")
	if cmd == nil || m.activeQuery != "date:1w.." || m.activeTitle != "test / week" || !m.loading || m.focus != mailPane {
		t.Fatalf("query=%q title=%q loading=%v focus=%v", m.activeQuery, m.activeTitle, m.loading, m.focus)
	}
}

func TestViewMatchesTerminalAndColumns(t *testing.T) {
	m := testModel(t)
	content := m.View().Content
	for _, want := range []string{"Subject", "From", "Started", "Last Reply", "PROFILES", "test", "Drafts", "Sent", "Re: subject"} {
		if !strings.Contains(content, want) {
			t.Errorf("view missing %q", want)
		}
	}
	if strings.Contains(content, "────") {
		t.Error("sidebar contains a divider row")
	}
	if strings.Contains(content, "NORMAL │") {
		t.Error("status bar contains a static mode label")
	}
	lines := strings.Split(content, "\n")
	if len(lines) != 25 {
		t.Fatalf("lines=%d", len(lines))
	}
	for i, line := range lines {
		if lipgloss.Width(line) != 100 {
			t.Fatalf("line %d width=%d", i, lipgloss.Width(line))
		}
	}
}

func TestViewUsesAppBackgroundForTerminalErases(t *testing.T) {
	m := testModel(t)
	view := m.View()
	want := m.theme.Styles().App.GetBackground()
	if !reflect.DeepEqual(view.BackgroundColor, want) {
		t.Fatalf("terminal background = %v, want app background %v", view.BackgroundColor, want)
	}
}

func TestEmptyProfilesRender(t *testing.T) {
	m := NewModel(&Config{Profiles: map[string]lorekit.ResolvedProfile{}, Editor: []string{"vi"}})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m = updated.(Model)
	if cmd := m.Init(); cmd == nil {
		t.Fatal("empty config should still listen for status events")
	}
	if !strings.Contains(m.View().Content, "Ctrl+B sidebar") {
		t.Fatal("empty model did not render its status bar")
	}
}

func TestModelUsesConfiguredProfileOrder(t *testing.T) {
	config := &Config{
		Profiles: map[string]lorekit.ResolvedProfile{
			"kernel-mm":  {Label: "kernel-mm", Maildir: t.TempDir()},
			"qemu-devel": {Label: "qemu-devel", Maildir: t.TempDir()},
			"test":       {Label: "test", Maildir: t.TempDir()},
		},
		ProfileOrder: []string{"qemu-devel", "test", "kernel-mm"},
		Editor:       []string{"true"},
	}
	m := NewModel(config)
	var got []string
	for _, entry := range m.entries {
		if entry.kind == profileRow {
			got = append(got, entry.label)
		}
	}
	want := []string{"qemu-devel", "test", "kernel-mm"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sidebar profile order=%v want %v", got, want)
	}
	if m.activeProfile != want[0] {
		t.Fatalf("active profile=%q want %q", m.activeProfile, want[0])
	}
}

func TestActivePaneShowsOnlyActiveSelection(t *testing.T) {
	m := testModel(t)
	sidebar := m.renderSidebar(30, 10)
	mail := m.renderMail(80, 10)
	if !strings.Contains(sidebar[1], "▶") {
		t.Fatal("sidebar cursor is not marked while the sidebar is active")
	}
	if strings.Contains(sidebar[1], "[▶") {
		t.Fatal("sidebar still uses bracket focus markers")
	}
	if strings.Contains(mail[1], "▶") {
		t.Fatal("mail cursor is marked while the sidebar is active")
	}

	m.focus = mailPane
	sidebar = m.renderSidebar(30, 10)
	mail = m.renderMail(80, 10)
	if strings.Contains(sidebar[1], "▶") {
		t.Fatal("sidebar cursor is still marked while the mail pane is active")
	}
	if !strings.Contains(mail[1], "▶") {
		t.Fatal("mail cursor is not marked while the mail pane is active")
	}
}
