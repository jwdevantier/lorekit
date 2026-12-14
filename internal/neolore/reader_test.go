package neolore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

func TestMessageReaderHeadersQuotesWrappingAndScrollbar(t *testing.T) {
	message := lorekit.RawMessage{Mail: lorekit.Mail{Subject: "reader", BodyText: "new prose\n> quoted prose\n>> deeper quote\nlast line\n"}, Headers: map[string]string{
		"From": "Alice <alice@example>", "To": "Bob <bob@example>, Carol <carol@example>", "Subject": "reader", "X-Ignored": "no",
	}}
	reader := newMessageReader(message, []string{"From", "Subject", "Cc"})
	if len(reader.logical) != 8 {
		t.Fatalf("logical lines=%d", len(reader.logical))
	}
	if reader.logical[0].spans[0].text != "From: " || reader.logical[1].spans[0].text != "Subject: " {
		t.Fatalf("header order: %#v", reader.logical)
	}
	if reader.logical[4].spans[0].style != readerQuote || reader.logical[5].spans[0].style != readerQuote || reader.logical[3].spans[0].style != readerBody || reader.logical[6].spans[0].style != readerBody {
		t.Fatal("quote style assignment")
	}
	reader.render(20, 3, DefaultTheme().Styles())
	if len(reader.lines) == 0 {
		t.Fatal("no wrapped lines")
	}
	start, size := reader.scrollbar(3)
	if start != 0 || size != 1 {
		t.Fatalf("initial scrollbar start=%d size=%d", start, size)
	}
	reader.scroll(1000, 3)
	if reader.offset != reader.maxOffset(3) {
		t.Fatal("scroll was not clamped")
	}
	start, _ = reader.scrollbar(3)
	if start == 0 {
		t.Fatal("scrollbar did not move")
	}
	rendered := reader.render(20, 3, DefaultTheme().Styles())
	for _, line := range strings.Split(rendered, "\n") {
		if lipgloss.Width(line) != 20 {
			t.Fatalf("rendered width=%d want 20", lipgloss.Width(line))
		}
	}
}

func TestReaderLongTabbedPatchLineCannotWidenPopup(t *testing.T) {
	message := lorekit.RawMessage{Mail: lorekit.Mail{BodyText: "---\n+\tmm_slot = slot ? mm_slot_entry(slot, struct khugepaged_mm_slot, slot) : NULL;\n"}}
	reader := newMessageReader(message, nil)
	for _, width := range []int{20, 40, 80} {
		rendered := reader.render(width, 8, DefaultTheme().Styles())
		if strings.Contains(rendered, "\t") {
			t.Fatal("raw tab reached terminal")
		}
		for _, line := range strings.Split(rendered, "\n") {
			if got := lipgloss.Width(line); got != width {
				t.Fatalf("width %d produced line width %d", width, got)
			}
		}
	}
}

func TestMessageReaderDiffHighlighting(t *testing.T) {
	message := lorekit.RawMessage{Mail: lorekit.Mail{BodyText: "before\n---\n+added\n-removed\n+++ b/file\n--- a/file\n> +quoted\n-- \n-after signature\n"}}
	reader := newMessageReader(message, nil)
	styles := make(map[string]readerStyle)
	for _, line := range reader.logical {
		if len(line.spans) > 0 {
			styles[line.spans[0].text] = line.spans[0].style
		}
	}
	for text, want := range map[string]readerStyle{
		"before": readerBody, "---": readerDiffMeta,
		"+added": readerDiffAdd, "-removed": readerDiffDelete,
		"+++ b/file": readerDiffMeta, "--- a/file": readerDiffMeta,
		"> +quoted": readerQuote, "-- ": readerBody, "-after signature": readerBody,
	} {
		if styles[text] != want {
			t.Errorf("%q style=%v want %v", text, styles[text], want)
		}
	}
}

func TestModelOpenReadAndCloseMessage(t *testing.T) {
	m := testModel(t)
	profile := m.profiles[m.activeProfile]
	if err := os.MkdirAll(filepath.Join(profile.Maildir, "cur"), 0o755); err != nil {
		t.Fatal(err)
	}
	raw := []byte("From: Alice <alice@example>\nSubject: reader\nDate: Thu, 01 Jan 2026 00:00:00 +0000\nMessage-ID: <root>\n\nnew prose\n> quoted\n")
	if err := os.WriteFile(filepath.Join(profile.Maildir, "cur", "stable:2,S"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	m.roots[0].Message.Filename = "cur/stable"
	m.focus = mailPane
	m.rebuildRows()
	m, cmd := pressModel(t, m, "enter")
	if cmd == nil || !m.loading {
		t.Fatal("message load did not start")
	}
	updated, _ := m.Update(runCmd(t, cmd))
	m = updated.(Model)
	if m.reader == nil {
		t.Fatalf("reader did not open: %s", m.status)
	}
	content := m.View().Content
	for _, want := range []string{"From:", "reader", "new prose", "quoted"} {
		if !strings.Contains(content, want) {
			t.Errorf("reader missing %q", want)
		}
	}
	m, _ = pressModel(t, m, "j")
	m, _ = pressModel(t, m, "esc")
	if m.reader != nil || m.mailCursor != 0 || len(m.rows) != 2 {
		t.Fatal("Esc did not restore the mail list")
	}
}
