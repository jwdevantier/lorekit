package neolore

import (
	"fmt"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

// frameState is one layout the frame can be in, paired with the keys that reach
// it from a fresh model.
type frameState struct {
	name string
	keys []string
	set  func(*Model)
}

func frameStates() []frameState {
	return []frameState{
		{name: "default"},
		{name: "no-sidebar", keys: []string{"ctrl+b"}},
		{name: "which-key", keys: []string{"space"}},
		{name: "submenu", keys: []string{"space", "S"}},
		{name: "search", keys: []string{"space", "s"}},
		{name: "search-help", keys: []string{"space", "s", "ctrl+h"}},
		{name: "help", keys: []string{"?"}},
		{name: "reader", set: func(m *Model) {
			message := lorekit.RawMessage{Mail: lorekit.Mail{Subject: "reader", BodyText: "prose\n> quote\nlast\n"}, Headers: map[string]string{"From": "Alice <alice@example>", "Subject": "reader"}}
			m.reader = newMessageReader(message, []string{"From", "Subject"})
		}},
		{name: "draft-menu", set: func(m *Model) { m.menu, m.menuPath = "draft", nil }},
	}
}

// TestFrameAlwaysFillsTheTerminalExactly asserts the invariant the terminal
// renderer relies on: the view is exactly one frame of width x height cells. A
// frame that is short leaves trailing rows to be erased, one that is tall loses
// its bottom rows, and one that is too wide wraps. All three produce the kind of
// stale-cell artifact that made the sidebar separator stop part way down.
func TestFrameAlwaysFillsTheTerminalExactly(t *testing.T) {
	sizes := [][2]int{{200, 59}, {150, 50}, {120, 40}, {100, 30}, {80, 24}, {61, 21}, {40, 12}, {32, 8}}
	for _, size := range sizes {
		width, height := size[0], size[1]
		for _, state := range frameStates() {
			m := testModel(t)
			updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
			m = updated.(Model)
			for _, key := range state.keys {
				updated, _ = m.Update(keyMessage(key))
				m = updated.(Model)
			}
			if state.set != nil {
				state.set(&m)
			}
			label := fmt.Sprintf("%s %dx%d", state.name, width, height)
			content := m.View().Content
			lines := strings.Split(content, "\n")
			if len(lines) != height {
				t.Errorf("%s: frame has %d lines, want %d", label, len(lines), height)
			}
			for i, line := range lines {
				if got := lipgloss.Width(line); got != width {
					t.Errorf("%s: line %d is %d cells wide, want %d", label, i, got, width)
					break
				}
			}
			if index := strings.IndexFunc(stripANSI(content), isControl); index >= 0 {
				r, _ := utf8.DecodeRuneInString(stripANSI(content)[index:])
				t.Errorf("%s: frame contains control character %U at byte %d", label, r, index)
			}
		}
	}
}

func isControl(r rune) bool {
	return r != '\n' && unicode.IsControl(r)
}

// stripANSI removes escape sequences so tests can inspect the text the terminal
// is meant to show.
func stripANSI(value string) string {
	var out strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] != 0x1b {
			out.WriteByte(value[i])
			continue
		}
		i++
		if i >= len(value) {
			break
		}
		switch value[i] {
		case '[': // CSI: parameters then a final byte in @..~
			i++
			for i < len(value) && (value[i] < 0x40 || value[i] > 0x7e) {
				i++
			}
		case ']': // OSC: terminated by BEL or ST
			for i < len(value) && value[i] != 0x07 {
				if value[i] == 0x1b && i+1 < len(value) && value[i+1] == '\\' {
					i++
					break
				}
				i++
			}
		}
	}
	return out.String()
}

// TestSanitizeCellReplacesControlCharacters guards the terminal desync a tab or
// escape byte in a subject would cause: the terminal moves to its next tab stop
// while the frame accounting still counts one cell.
func TestSanitizeCellReplacesControlCharacters(t *testing.T) {
	cases := map[string]string{
		"tab\there":         "tab here",
		"two\r\nlines":      "two  lines",
		"escape\x1b[31mred": "escape [31mred",
		"bell\x07":          "bell ",
		"plain text":        "plain text",
	}
	for input, want := range cases {
		if got := sanitizeCell(input); got != want {
			t.Errorf("sanitizeCell(%q) = %q, want %q", input, got, want)
		}
	}
}

// TestSubjectControlCharactersStayInsideTheirCells makes sure a hostile subject
// cannot break the row layout.
func TestSubjectControlCharactersStayInsideTheirCells(t *testing.T) {
	m := testModel(t)
	m.rows = []MailRow{{Node: testNode("tabbed", "subject\twith\ttabs\r\nand newline", "Alice <alice@example>", 10)}}
	content := stripANSI(m.View().Content)
	if index := strings.IndexFunc(content, isControl); index >= 0 {
		t.Fatalf("frame contains control character at byte %d", index)
	}
}

// TestLayoutChangeRepaintsEvenWhenTheUpdateHasWork covers the case the old
// "clear the screen when the body height changes" guard missed: an update that
// closes a bottom panel *and* schedules work of its own still has to repaint the
// whole frame.
func TestLayoutChangeRepaintsEvenWhenTheUpdateHasWork(t *testing.T) {
	m := testModel(t)
	m.menu, m.menuPath = "draft", nil
	updated, cmd := m.Update(draftSendFinishedMsg{request: m.request, path: "draft"})
	m = updated.(Model)
	if m.menu != "" {
		t.Fatal("draft menu did not close")
	}
	if cmd == nil {
		t.Fatal("closing the menu scheduled no command")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("update returned %T, want a batch carrying the repaint", msg)
	}
	if len(batch) != 2 {
		t.Fatalf("batch has %d commands, want the reload and the repaint", len(batch))
	}
}

// TestSidebarToggleRepaintsWholeFrame records that hiding the sidebar reflows
// every row; an incremental cell diff cannot be trusted to move the separator.
func TestSidebarToggleRepaintsWholeFrame(t *testing.T) {
	m := testModel(t)
	updated, cmd := m.Update(keyMessage("ctrl+b"))
	m = updated.(Model)
	if m.sidebar {
		t.Fatal("sidebar did not hide")
	}
	if cmd == nil {
		t.Fatal("toggling the sidebar scheduled no repaint")
	}
}

// TestFirstLoadRepaintsTheStartupFrame records the safety net for the launch
// case: the first frame is drawn before the terminal size and the mail are
// known, so the frame that replaces it is painted from scratch.
func TestFirstLoadRepaintsTheStartupFrame(t *testing.T) {
	m := NewModel(&Config{Profiles: map[string]lorekit.ResolvedProfile{
		"test": {Label: "test", Maildir: t.TempDir()},
	}, Editor: []string{"true"}})
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = updated.(Model)
	if m.settled {
		t.Fatal("model claims to be settled before the first load")
	}
	updated, cmd := m.Update(threadsLoadedMsg{request: m.request})
	m = updated.(Model)
	if !m.settled {
		t.Fatal("first load did not settle the frame")
	}
	if cmd == nil {
		t.Fatal("first load did not request a full repaint")
	}
	updated, cmd = m.Update(threadsLoadedMsg{request: m.request, roots: m.roots})
	m = updated.(Model)
	if cmd != nil {
		t.Fatal("a later load requested a redundant full repaint")
	}
}
