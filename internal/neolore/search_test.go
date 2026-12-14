package neolore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

func searchableModel(t *testing.T) Model {
	t.Helper()
	root := t.TempDir()
	for _, sub := range []string{"cur", "new", "tmp"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	messages := map[string]string{
		"needle": "Message-ID: <needle@example>\nFrom: Alice <alice@example>\nSubject: needle\nDate: Thu, 01 Jan 2026 00:00:00 +0000\n\nbody\n",
		"other":  "Message-ID: <other@example>\nFrom: Bob <bob@example>\nSubject: other\nDate: Thu, 01 Jan 2026 01:00:00 +0000\n\nbody\n",
	}
	for name, raw := range messages {
		if err := os.WriteFile(filepath.Join(root, "new", name), []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	db, err := lorekit.OpenIndex(lorekit.IndexPath(root))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := lorekit.IndexMaildir(context.Background(), db, root, nil); err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	db.Close()
	m := NewModel(&Config{Profiles: map[string]lorekit.ResolvedProfile{"test": {Label: "test", Maildir: root}}, Editor: []string{"true"}})
	roots, err := m.profileThreads(m.profiles["test"], "")
	if err != nil {
		t.Fatal(err)
	}
	updated, _ := m.Update(threadsLoadedMsg{request: m.request, roots: roots})
	m = updated.(Model)
	if len(m.baseRoots) != 2 || m.threadCache["test"] == nil {
		t.Fatalf("base roots=%d", len(m.baseRoots))
	}
	return m
}

func openSearch(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "s")
	return m
}

func typeSearch(t *testing.T, m Model, input string) (Model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, r := range input {
		m, cmd = pressModel(t, m, string(r))
	}
	return m, cmd
}

func runSearch(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatal("no search evaluation scheduled")
	}
	message := runCmd(t, cmd)
	updated, eval := m.Update(message)
	m = updated.(Model)
	if eval == nil {
		t.Fatal("no database evaluation returned")
	}
	updated, _ = m.Update(eval())
	return updated.(Model)
}

func TestWhichKeyOpensSearchAndClosesReader(t *testing.T) {
	m := searchableModel(t)
	m.reader = &MessageReader{title: "needle"}
	m = openSearch(t, m)
	if !m.searchActive || m.reader != nil {
		t.Fatalf("active=%v reader=%v", m.searchActive, m.reader)
	}
	if content := m.View().Content; !strings.Contains(content, "🔍") {
		t.Fatal("search panel not rendered")
	}
}

func TestBareSlashNoLongerOpensSearch(t *testing.T) {
	m := searchableModel(t)
	m, _ = pressModel(t, m, "/")
	if m.searchActive || m.searchInput != "" {
		t.Fatal("bare / opened search")
	}
}

func TestLiveSearchFiltersAndRetainsAfterClose(t *testing.T) {
	m := searchableModel(t)
	m = openSearch(t, m)
	if !m.searchActive {
		t.Fatal("search did not open")
	}
	m, cmd := typeSearch(t, m, "subject:needle")
	m = runSearch(t, m, cmd)
	if len(m.roots) != 1 || firstSubject(m.roots[0]) != "needle" || m.filterQuery != "subject:needle" {
		t.Fatalf("roots=%d filter=%q", len(m.roots), m.filterQuery)
	}
	m, _ = pressModel(t, m, "esc")
	if m.searchActive || m.filterQuery != "subject:needle" || len(m.roots) != 1 {
		t.Fatal("closing search discarded filter")
	}
}

func TestSearchAcceptsQueryCharactersAndHelp(t *testing.T) {
	m := searchableModel(t)
	m = openSearch(t, m)
	m, _ = typeSearch(t, m, "q/h dfn:lib/xarray.c")
	if m.searchInput != "q/h dfn:lib/xarray.c" {
		t.Fatalf("input=%q", m.searchInput)
	}
	m, _ = pressModel(t, m, "ctrl+h")
	if !m.searchHelp || !strings.Contains(m.View().Content, "SEARCH SYNTAX") {
		t.Fatal("syntax help did not open")
	}
	m, _ = pressModel(t, m, "esc")
	if m.searchHelp || !m.searchActive {
		t.Fatal("help did not return to search")
	}
}

func TestInvalidSearchKeepsLastValidResultsAndShowsError(t *testing.T) {
	m := searchableModel(t)
	m = openSearch(t, m)
	m, _ = typeSearch(t, m, "from:alice AND (")
	if m.searchError == "" || len(m.roots) != 2 {
		t.Fatalf("error=%q roots=%d", m.searchError, len(m.roots))
	}
	content := m.View().Content
	if !strings.Contains(content, m.searchError) || !strings.Contains(content, "🔍") {
		t.Fatal("search panel/error not rendered")
	}
	panel := m.renderSearchPanel()
	if lipgloss.Width(panel) != m.width {
		t.Fatalf("panel width=%d want %d", lipgloss.Width(panel), m.width)
	}
	if bold := m.theme.Styles().SearchError.GetBold(); !bold {
		t.Fatal("search error is not bold")
	}
}

func TestSearchCacheAndStaleResults(t *testing.T) {
	m := searchableModel(t)
	cached := m.threadCache["test"]
	roots, err := m.profileThreads(m.profiles["test"], "")
	if err != nil || len(roots) != 2 || roots[0] != cached.roots[0] {
		t.Fatalf("cache not reused: %v", err)
	}
	m.searchInput = "subject:needle"
	m.request++
	request := m.request
	result := m.evaluateSearch(request)().(searchEvalResultMsg)
	m.request++
	updated, _ := m.Update(result)
	m = updated.(Model)
	if m.filterQuery != "" || len(m.roots) != 2 {
		t.Fatal("stale result changed model")
	}
}

func TestClearSearchRestoresCachedRoots(t *testing.T) {
	m := searchableModel(t)
	m.searchActive = true
	m, _ = pressModel(t, m, "ctrl+u")
	m = runSearch(t, m, func() tea.Msg { return searchEvalRequestMsg{request: m.request} })
	if len(m.roots) != 2 || m.filterQuery != "" || m.searchInput != "" {
		t.Fatalf("roots=%d query=%q", len(m.roots), m.filterQuery)
	}
}

func Example_searchSyntaxHelp() {
	fmt.Println(strings.Split(searchSyntaxHelp, "\n")[0])
	// Output: SEARCH SYNTAX
}
