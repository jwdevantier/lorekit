package neolore

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

const searchDebounce = 180 * time.Millisecond

// beginSearch opens the live search panel. An open reader is dismissed so the
// panel and filtered results are visible.
func (m Model) beginSearch() (tea.Model, tea.Cmd) {
	m.reader = nil
	m.searchActive = true
	m.searchError = ""
	m.searchCursor = len([]rune(m.searchInput))
	return m, nil
}

func (m Model) searchKey(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if key.Mod.Contains(tea.ModCtrl) && key.Code == 'c' {
		return m, tea.Quit
	}
	if key.Code == tea.KeyEscape || key.Code == tea.KeyEnter {
		m.searchActive = false
		return m, nil
	}
	if key.Mod.Contains(tea.ModCtrl) && key.Code == 'h' {
		m.searchHelp = true
		return m, nil
	}
	runes := []rune(m.searchInput)
	m.searchCursor = max(0, min(m.searchCursor, len(runes)))
	edited := false
	switch {
	case key.Mod.Contains(tea.ModCtrl) && key.Code == 'u':
		m.searchInput, m.searchCursor, edited = "", 0, true
	case key.Code == tea.KeyLeft:
		m.searchCursor = max(0, m.searchCursor-1)
	case key.Code == tea.KeyRight:
		m.searchCursor = min(len(runes), m.searchCursor+1)
	case key.Code == tea.KeyHome:
		m.searchCursor = 0
	case key.Code == tea.KeyEnd:
		m.searchCursor = len(runes)
	case key.Code == tea.KeyBackspace:
		if m.searchCursor > 0 {
			runes = append(runes[:m.searchCursor-1], runes[m.searchCursor:]...)
			m.searchCursor--
			m.searchInput, edited = string(runes), true
		}
	case key.Code == tea.KeyDelete:
		if m.searchCursor < len(runes) {
			runes = append(runes[:m.searchCursor], runes[m.searchCursor+1:]...)
			m.searchInput, edited = string(runes), true
		}
	case key.Text != "":
		insert := []rune(key.Text)
		updated := make([]rune, 0, len(runes)+len(insert))
		updated = append(updated, runes[:m.searchCursor]...)
		updated = append(updated, insert...)
		updated = append(updated, runes[m.searchCursor:]...)
		m.searchCursor += len(insert)
		m.searchInput, edited = string(updated), true
	}
	if edited {
		return m, m.searchEdited()
	}
	return m, nil
}

func (m *Model) searchEdited() tea.Cmd {
	m.request++
	request := m.request
	m.searchError = ""
	if query := strings.TrimSpace(m.searchInput); query != "" {
		if _, err := lorekit.ParseQuery(query); err != nil {
			m.searchError = err.Error()
			return nil
		}
	}
	return tea.Tick(searchDebounce, func(time.Time) tea.Msg { return searchEvalRequestMsg{request: request} })
}

func (m Model) evaluateSearch(request int) tea.Cmd {
	query := strings.TrimSpace(m.searchInput)
	profile := m.profiles[m.activeProfile]
	roots := m.baseRoots
	return func() tea.Msg {
		if query == "" {
			return searchEvalResultMsg{request: request, roots: roots}
		}
		db, err := lorekit.OpenIndex(lorekit.IndexPath(profile.Maildir))
		if err != nil {
			return searchEvalResultMsg{request: request, err: err}
		}
		defer db.Close()
		filtered, err := filterThreadRoots(db, roots, query)
		return searchEvalResultMsg{request: request, query: query, roots: filtered, err: err}
	}
}

func (m Model) renderSearchPanel() string {
	styles := m.theme.Styles()
	width := max(10, m.width-6)
	input := []rune(m.searchInput)
	cursor := max(0, min(m.searchCursor, len(input)))
	visible := string(input[:cursor]) + "▏" + string(input[cursor:])
	lines := []string{styles.SearchIcon.Render("🔍 ") + styles.SearchInput.Render(fitLine(visible, width-3))}
	if m.searchError != "" {
		lines = append(lines, styles.SearchError.Render(fitLine(m.searchError, width)))
	}
	lines = append(lines, styles.PopupActionKey.Render("esc")+styles.PopupDescription.Render(" close search  ")+styles.PopupActionKey.Render("ctrl+h")+styles.PopupDescription.Render(" search syntax"))
	return styles.SearchPanel.Width(m.width).Render(strings.Join(lines, "\n"))
}

const searchSyntaxHelp = `SEARCH SYNTAX

Words are prefix-matched; quoted phrases are exact:
  patch  "memory leak"

Fields:
  from:alice       subject:patch      body:dma
  to:list          cc:maintainer      addr:me@example.com
  list:linux-mm    dfn:lib/xarray.c

AND binds more tightly than OR; NOT binds most tightly:
  from:alice AND (subject:patch OR subject:fix)
  NOT from:bob

Dates are relative and use two dots:
  date:1w..        date:3d..1d       date:6mo..

Examples:
  from:alice AND date:1w..
  dfn:lib/xarray.c AND NOT subject:RFC

Implicit AND is not supported. Esc closes this help.`
