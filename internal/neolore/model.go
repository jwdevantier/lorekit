package neolore

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

type pane int

const (
	sidebarPane pane = iota
	mailPane
)

type sidebarKind int

const (
	profileRow sidebarKind = iota
	viewRow
	draftsRow
	sentRow
)

type sidebarEntry struct {
	kind    sidebarKind
	label   string
	profile string
	query   string
}

type threadsLoadedMsg struct {
	request         int
	roots           []*lorekit.ThreadNode
	draftPaths      map[*lorekit.ThreadNode]string
	tags            map[string]string
	tagsErr         error
	selectDraftPath string
	openDraftMenu   bool
	err             error
}

type editorFinishedMsg struct {
	path string
	err  error
}

type draftSendFinishedMsg struct {
	request int
	path    string
	err     error
}

type messageLoadedMsg struct {
	request int
	reader  *MessageReader
	err     error
}

type fetchProgressMsg struct {
	request  int
	progress lorekit.Progress
}

type statusEventMsg struct {
	text string
}

type luaEventMsg struct {
	event lorekit.LuaEvent
}

type luaExecRequestMsg struct {
	request lorekit.ExecRequest
}

type interactiveExecFinishedMsg struct {
	err error
}

type fetchFinishedMsg struct {
	request int
	label   string
	indexed int
	err     error
}

type searchEvalRequestMsg struct{ request int }

type searchEvalResultMsg struct {
	request int
	query   string
	roots   []*lorekit.ThreadNode
	err     error
}

type Model struct {
	config  *Config
	theme   Theme
	leader  string
	width   int
	height  int
	now     func() time.Time
	sidebar bool
	focus   pane
	help    bool

	entries       []sidebarEntry
	sidebarCursor int
	profiles      map[string]lorekit.ResolvedProfile
	activeProfile string
	activeQuery   string
	activeTitle   string
	showingDrafts bool
	showingSent   bool
	request       int
	loading       bool
	settled       bool // the first view load has replaced the startup placeholder

	roots        []*lorekit.ThreadNode
	rows         []MailRow
	tags         map[string]string
	tagColors    map[rune]string
	mailCursor   int
	mailOffset   int
	sortMode     SortMode
	reverse      bool
	menu         string
	menuPath     []string
	menus        map[string]*menuNode
	collapsed    map[*lorekit.ThreadNode]bool
	draftPaths   map[*lorekit.ThreadNode]string
	pendingG     bool
	reader       *MessageReader
	baseRoots    []*lorekit.ThreadNode
	threadCache  map[string]*profileCacheEntry
	fetchQueue   chan fetchProgressMsg
	searchActive bool
	searchHelp   bool
	searchInput  string
	searchCursor int
	searchError  string
	filterQuery  string
	status       string
}

func NewModel(config *Config) Model {
	if config.Leader == "" {
		config.Leader = "space"
	}
	if len(config.MessageHeaders) == 0 {
		config.MessageHeaders = append([]string(nil), DefaultMessageHeaders...)
	}
	theme := config.Theme
	if theme.groups == nil {
		theme = DefaultTheme()
	}
	menus := config.Menus
	if menus == nil {
		menus, _ = buildMenus(nil, config.Tags)
	}
	tagColors := make(map[rune]string, len(config.Tags))
	for _, def := range config.Tags {
		tagColors[def.Glyph] = def.Color
	}
	m := Model{
		config: config, theme: theme, leader: config.Leader, width: 100, height: 30, now: time.Now, menus: menus,
		sidebar: true, profiles: config.Profiles, sortMode: SortLastReply, tags: make(map[string]string), tagColors: tagColors,
		collapsed: make(map[*lorekit.ThreadNode]bool), draftPaths: make(map[*lorekit.ThreadNode]string), threadCache: make(map[string]*profileCacheEntry), fetchQueue: make(chan fetchProgressMsg, 32),
		status: "Ctrl+B sidebar · Tab pane · ? help",
	}
	order := config.ProfileOrder
	if len(order) == 0 && config.Runtime != nil {
		order = config.Runtime.ProfileOrder()
	}
	labels := make([]string, 0, len(config.Profiles))
	seen := make(map[string]bool)
	for _, label := range order {
		if _, ok := config.Profiles[label]; ok && !seen[label] {
			labels = append(labels, label)
			seen[label] = true
		}
	}
	var rest []string
	for label := range config.Profiles {
		if !seen[label] {
			rest = append(rest, label)
		}
	}
	sort.Strings(rest)
	labels = append(labels, rest...)
	if len(labels) > 0 {
		m.activeProfile, m.activeTitle, m.request, m.loading = labels[0], labels[0], 1, true
	}
	for _, label := range labels {
		m.entries = append(m.entries, sidebarEntry{kind: profileRow, label: label, profile: label})
		profile := config.Profiles[label]
		for _, view := range profile.Views {
			m.entries = append(m.entries, sidebarEntry{kind: viewRow, label: view.Label, profile: label, query: view.Query})
		}
		m.entries = append(m.entries, sidebarEntry{kind: draftsRow, label: "Drafts", profile: label})
		m.entries = append(m.entries, sidebarEntry{kind: sentRow, label: "Sent", profile: label})
	}
	return m
}

func (m Model) Init() tea.Cmd {
	subscriptions := []tea.Cmd{m.waitLuaEvent, m.waitExec, m.waitFetchProgress}
	if len(m.profiles) == 0 {
		return tea.Batch(subscriptions...)
	}
	label := m.entries[0].profile
	return tea.Batch(m.load(label, "", label, false, m.request), tea.Batch(subscriptions...))
}

func (m Model) waitLuaEvent() tea.Msg {
	if m.config == nil || m.config.Runtime == nil {
		return nil
	}
	event, ok := <-m.config.Runtime.Events()
	if !ok {
		return nil
	}
	return luaEventMsg{event: event}
}

func (m Model) waitExec() tea.Msg {
	if m.config == nil || m.config.Runtime == nil {
		return nil
	}
	request, ok := <-m.config.Runtime.ExecRequests()
	if !ok {
		return nil
	}
	return luaExecRequestMsg{request: request}
}

func statusText(event lorekit.Event) string {
	if event.Method != "status" {
		return ""
	}
	switch data := event.Data.(type) {
	case string:
		return data
	case map[string]any:
		if text, ok := data["text"].(string); ok {
			return text
		}
	}
	return ""
}

func (m Model) waitFetchProgress() tea.Msg {
	progress, ok := <-m.fetchQueue
	if !ok {
		return nil
	}
	return progress
}

func (m Model) load(label, query, title string, drafts bool, request int) tea.Cmd {
	profile := m.profiles[label]
	return func() tea.Msg {
		var roots []*lorekit.ThreadNode
		var err error
		paths := make(map[*lorekit.ThreadNode]string)
		if drafts {
			roots, paths, err = loadDraftThreads(profile)
		} else if m.showingSent {
			roots, err = loadSentThreads(profile)
		} else {
			roots, err = m.profileThreads(profile, query)
		}
		tags, tagsErr := loadProfileTags(profile)
		return threadsLoadedMsg{request: request, roots: roots, draftPaths: paths, tags: tags, tagsErr: tagsErr, err: err}
	}
}

func (m Model) loadEditedDraft(path string) tea.Cmd {
	load := m.load(m.activeProfile, "", m.activeTitle, true, m.request)
	return func() tea.Msg {
		msg := load().(threadsLoadedMsg)
		msg.selectDraftPath = path
		msg.openDraftMenu = true
		return msg
	}
}

// frameShape is the geometry of one rendered frame. The terminal renderer
// repaints incrementally, cell by cell, which means a frame whose shape changed
// (a bottom panel opening or closing, the sidebar toggling, a popup appearing)
// can leave cells behind at the boundary of the old layout. Repainting the whole
// screen whenever the shape changes keeps that class of artifact out.
type frameShape struct {
	width, height int
	body          int
	sidebar       bool
	popup         string
}

// frameShape reports the shape [Model.View] will render for the current state.
// The body height already folds in the search panel and which-key panel heights,
// so a panel that appears, disappears or changes size always changes the shape.
func (m Model) frameShape() frameShape {
	shape := frameShape{width: m.width, height: m.height, body: m.bodyHeight(), sidebar: m.sidebar}
	switch {
	case m.reader != nil:
		shape.popup = "reader"
	case m.searchHelp:
		shape.popup = "search-help"
	case m.help:
		shape.popup = "help"
	}
	return shape
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	shape := m.frameShape()
	updated, cmd := m.update(msg)
	next := updated.(Model)
	if shape == next.frameShape() {
		return next, cmd
	}
	// Repaint the frame from scratch on any layout change, even when the update
	// also scheduled work of its own; the two are independent.
	if cmd == nil {
		return next, tea.ClearScreen
	}
	return next, tea.Batch(cmd, tea.ClearScreen)
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ensureMailVisible()
		return m, nil
	case threadsLoadedMsg:
		if msg.request != m.request {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.status = "error: " + msg.err.Error()
			return m, nil
		}
		m.roots, m.baseRoots, m.draftPaths = msg.roots, msg.roots, msg.draftPaths
		if msg.tags != nil {
			m.tags = msg.tags
		}
		m.filterQuery = ""
		m.collapsed = make(map[*lorekit.ThreadNode]bool)
		m.mailCursor, m.mailOffset = 0, 0
		m.rebuildRows()
		if len(m.roots) == 0 && m.activeQuery != "" {
			m.status = fmt.Sprintf("%s · 0 threads · no matches for %q", m.activeTitle, m.activeQuery)
		} else {
			m.status = fmt.Sprintf("%s · %d threads · %s · %s", m.activeTitle, len(m.roots), m.sortMode, sortDirection(m.reverse))
		}
		if msg.tagsErr != nil {
			m.status = "tags: " + msg.tagsErr.Error()
		}
		if msg.selectDraftPath != "" {
			for i, row := range m.rows {
				if m.draftPaths[row.Node] == msg.selectDraftPath {
					m.mailCursor = i
					m.ensureMailVisible()
					if msg.openDraftMenu {
						m.menu, m.menuPath = "draft", nil
						m.status = "draft saved: " + msg.selectDraftPath
					}
					break
				}
			}
		}
		// The first frame is drawn at the placeholder size before the terminal
		// size and the mail are known. Repaint it from scratch once the real
		// frame lands, so nothing from the placeholder frame survives.
		if !m.settled {
			m.settled = true
			return m, tea.ClearScreen
		}
		return m, nil
	case luaEventMsg:
		if msg.event.Event != nil {
			if text := statusText(*msg.event.Event); text != "" {
				m.status = text
			}
		}
		return m, m.waitLuaEvent
	case statusEventMsg:
		m.status = msg.text
		return m, m.waitLuaEvent
	case luaExecRequestMsg:
		return m, tea.Batch(m.waitExec, execInteractive(msg.request))
	case interactiveExecFinishedMsg:
		if msg.err != nil {
			m.status = "terminal: " + msg.err.Error()
		}
		return m, nil
	case whichKeyActionFinishedMsg:
		m.loading = false
		if msg.err != nil {
			m.status = msg.description + ": " + msg.err.Error()
		} else if msg.action != "" {
			return m.performMenuAction(msg.action)
		} else if msg.status != "" {
			m.status = msg.status
		} else {
			m.status = msg.description + ": done"
		}
		return m, nil
	case fetchProgressMsg:
		if msg.request == m.request {
			progress := msg.progress
			if progress.Total != nil {
				m.status = fmt.Sprintf("fetch: %s %d/%d", progress.Note, progress.Done, *progress.Total)
			} else {
				m.status = fmt.Sprintf("fetch: %s %d", progress.Note, progress.Done)
			}
		}
		return m, m.waitFetchProgress
	case fetchFinishedMsg:
		if msg.request != m.request {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.status = "fetch: " + msg.err.Error()
			return m, nil
		}
		delete(m.threadCache, msg.label)
		m.request++
		m.loading = true
		m.status = fmt.Sprintf("fetch: indexed %d new messages; reloading", msg.indexed)
		return m, m.load(m.activeProfile, m.activeQuery, m.activeTitle, m.showingDrafts, m.request)
	case searchEvalRequestMsg:
		if msg.request != m.request {
			return m, nil
		}
		return m, m.evaluateSearch(msg.request)
	case searchEvalResultMsg:
		if msg.request != m.request {
			return m, nil
		}
		if msg.err != nil {
			m.searchError = msg.err.Error()
			return m, nil
		}
		m.searchError = ""
		m.filterQuery = msg.query
		m.roots = msg.roots
		m.rebuildRows()
		if m.filterQuery == "" {
			m.status = fmt.Sprintf("%s · %d threads · all mail", m.activeTitle, len(m.roots))
		} else {
			m.status = fmt.Sprintf("%s · %d threads · filter: %s", m.activeTitle, len(m.roots), m.filterQuery)
		}
		return m, nil
	case messageLoadedMsg:
		if msg.request != m.request {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.status = "message: " + msg.err.Error()
			return m, nil
		}
		m.reader = msg.reader
		m.pendingG = false
		return m, nil
	case editorFinishedMsg:
		if msg.err != nil {
			m.status = "editor: " + msg.err.Error()
			if m.showingDrafts {
				m.request++
				m.loading = true
				return m, m.load(m.activeProfile, "", m.activeTitle, true, m.request)
			}
			return m, nil
		}
		m.showingDrafts = true
		m.showingSent = false
		m.activeQuery = ""
		m.activeTitle = m.activeProfile + " / Drafts"
		m.focus = mailPane
		for i, entry := range m.entries {
			if entry.kind == draftsRow && entry.profile == m.activeProfile {
				m.sidebarCursor = i
				break
			}
		}
		m.request++
		m.loading = true
		m.status = "draft saved: " + msg.path
		return m, m.loadEditedDraft(msg.path)
	case draftCreatedMsg:
		if msg.request != m.request {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.status = strings.ReplaceAll(msg.action, "-", " ") + ": " + msg.err.Error()
			return m, nil
		}
		m.status = "editing " + strings.ReplaceAll(msg.action, "-", " ") + " draft"
		return m, m.editor(msg.path)
	case draftSendFinishedMsg:
		if msg.request != m.request {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.menu = "draft"
			m.status = "send: " + msg.err.Error()
			return m, nil
		}
		m.menu = ""
		m.status = "draft sent"
		return m, m.load(m.activeProfile, "", m.activeTitle, true, m.request)
	case tea.KeyPressMsg:
		if m.searchHelp {
			if msg.Code == tea.KeyEscape || msg.Mod.Contains(tea.ModCtrl) && msg.Code == 'h' {
				m.searchHelp = false
			}
			return m, nil
		}
		if m.searchActive {
			return m.searchKey(msg)
		}
		if m.reader != nil && m.menu == "" {
			return m.readerKey(msg)
		}
		return m.key(msg)
	}
	return m, nil
}

func (m Model) key(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if key.Mod.Contains(tea.ModCtrl) && key.Code == 'c' {
		return m, tea.Quit
	}
	if m.menu != "" {
		return m.whichKey(key)
	}
	if m.isLeader(key) {
		m.menu, m.menuPath = "root", nil
		if _, err := m.selectedDraftPath(); err == nil {
			m.menu = "draft"
		}
		return m, nil
	}
	if key.Code == tea.KeyEscape && m.help {
		m.help = false
		return m, nil
	}
	if key.Text == "?" {
		m.help = !m.help
		return m, nil
	}
	if m.help {
		return m, nil
	}
	if key.Mod.Contains(tea.ModCtrl) && key.Code == 'b' {
		m.sidebar = !m.sidebar
		if !m.sidebar {
			m.focus = mailPane
		}
		return m, nil
	}
	if key.Code == tea.KeyTab {
		if m.sidebar {
			if m.focus == sidebarPane {
				m.focus = mailPane
			} else {
				m.focus = sidebarPane
			}
		}
		return m, nil
	}
	if key.Text == "q" {
		return m, tea.Quit
	}
	if key.Text == "u" && !key.Mod.Contains(tea.ModCtrl) {
		m.sortMode = SortLastReply
		m.rebuildRows()
		m.status = fmt.Sprintf("%s · %d threads · %s · %s", m.activeTitle, len(m.roots), m.sortMode, sortDirection(m.reverse))
		return m, nil
	}
	if key.Text == "r" {
		m.sortMode = SortRootDate
		m.rebuildRows()
		m.status = fmt.Sprintf("%s · %d threads · %s · %s", m.activeTitle, len(m.roots), m.sortMode, sortDirection(m.reverse))
		return m, nil
	}
	if key.Text == "F" {
		return m.startFetch()
	}
	if key.Text == "R" {
		delete(m.threadCache, m.activeProfile)
		m.request++
		m.loading = true
		return m, m.load(m.activeProfile, m.activeQuery, m.activeTitle, m.showingDrafts, m.request)
	}
	if m.focus == sidebarPane && m.sidebar {
		return m.sidebarKey(key)
	}
	return m.mailKey(key)
}

func (m Model) isLeader(key tea.KeyPressMsg) bool {
	if key.String() == m.leader || key.Text != "" && key.Text == m.leader {
		return true
	}
	aliases := map[string]string{"comma": ",", "period": ".", "semicolon": ";"}
	return key.Text != "" && key.Text == aliases[m.leader]
}

func (m Model) whichKey(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if key.Code == tea.KeyEscape || m.isLeader(key) && len(m.menuPath) == 0 {
		m.menu, m.menuPath = "", nil
		return m, nil
	}
	if key.Code == tea.KeyBackspace && len(m.menuPath) > 0 {
		m.menuPath = m.menuPath[:len(m.menuPath)-1]
		return m, nil
	}
	current := m.currentMenuNode()
	if current == nil {
		m.menu, m.menuPath = "", nil
		return m, nil
	}
	child := current.child(keySequenceToken(key))
	if child == nil || !child.isAction() && len(child.children) == 0 {
		m.menu, m.menuPath = "", nil
		return m, nil
	}
	if len(child.children) > 0 {
		m.menuPath = append(m.menuPath, child.key)
		return m, nil
	}
	return m.dispatchWhichKey(whichKeyItem{label: keySequenceLabel(child.key), description: child.description, node: child})
}

func (m Model) startFetch() (tea.Model, tea.Cmd) {
	if m.activeProfile == "" {
		m.status = "no profile selected"
		return m, nil
	}
	if m.loading {
		m.status = "another operation is already running"
		return m, nil
	}
	m.menu = ""
	m.request++
	request := m.request
	label := m.activeProfile
	profile := m.profiles[label]
	m.loading = true
	m.status = "fetch: starting " + label
	return m, func() tea.Msg {
		indexed, err := m.config.Runtime.FetchAndIndex(context.Background(), label, profile.Maildir, func(progress lorekit.Progress) {
			select {
			case m.fetchQueue <- fetchProgressMsg{request: request, progress: progress}:
			default:
			}
		})
		return fetchFinishedMsg{request: request, label: label, indexed: indexed, err: err}
	}
}

func sortDirection(reverse bool) string {
	if reverse {
		return "oldest first"
	}
	return "newest first"
}

func (m Model) sidebarKey(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Text == "j" || key.Code == tea.KeyDown:
		m.moveSidebar(1)
	case key.Text == "k" || key.Code == tea.KeyUp:
		m.moveSidebar(-1)
	case key.Code == tea.KeyEnter || key.Text == "l":
		return m.activateSidebar()
	}
	return m, nil
}

func (m *Model) moveSidebar(delta int) {
	next := m.sidebarCursor + delta
	if next >= 0 && next < len(m.entries) {
		m.sidebarCursor = next
	}
}

func (m Model) activateSidebar() (tea.Model, tea.Cmd) {
	if len(m.entries) == 0 {
		return m, nil
	}
	entry := m.entries[m.sidebarCursor]
	m.activeProfile = entry.profile
	m.showingDrafts = false
	m.showingSent = false
	switch entry.kind {
	case profileRow:
		m.activeQuery, m.activeTitle = "", entry.profile
	case viewRow:
		m.activeQuery, m.activeTitle = entry.query, entry.profile+" / "+entry.label
	case draftsRow:
		m.activeQuery, m.activeTitle, m.showingDrafts = "", entry.profile+" / Drafts", true
	case sentRow:
		m.activeQuery, m.activeTitle, m.showingSent = "", entry.profile+" / Sent", true
	default:
		return m, nil
	}
	m.request++
	m.loading = true
	m.focus = mailPane
	m.status = m.activeTitle
	return m, m.load(entry.profile, m.activeQuery, m.activeTitle, m.showingDrafts, m.request)
}

func (m Model) mailKey(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if len(m.rows) == 0 {
		return m, nil
	}
	switch {
	case key.Text == "j" || key.Code == tea.KeyDown:
		m.mailCursor = min(m.mailCursor+1, len(m.rows)-1)
		m.pendingG = false
	case key.Text == "k" || key.Code == tea.KeyUp:
		m.mailCursor = max(m.mailCursor-1, 0)
		m.pendingG = false
	case key.Text == "G":
		m.mailCursor = len(m.rows) - 1
	case key.Text == "g" && m.pendingG:
		m.mailCursor = 0
		m.pendingG = false
	case key.Text == "g":
		m.pendingG = true
	case key.Mod.Contains(tea.ModCtrl) && key.Code == 'd':
		m.mailCursor = min(m.mailCursor+m.mailPageSize()/2, len(m.rows)-1)
	case key.Mod.Contains(tea.ModCtrl) && key.Code == 'u':
		m.mailCursor = max(m.mailCursor-m.mailPageSize()/2, 0)
	case key.Text == "h" || key.Code == tea.KeyLeft:
		m.collapsed[m.rows[m.mailCursor].Node] = true
		m.rebuildRows()
	case key.Text == "l" || key.Code == tea.KeyRight:
		m.collapsed[m.rows[m.mailCursor].Node] = false
		m.rebuildRows()
	case key.Code == tea.KeyEnter:
		node := m.rows[m.mailCursor].Node
		if m.showingDrafts {
			if path := m.draftPaths[node]; path != "" {
				return m, m.editor(path)
			}
		} else {
			message := firstMessage(node)
			if message == nil || message.Filename == "" {
				m.status = "message has no indexed filename"
				return m, nil
			}
			profile := m.profiles[m.activeProfile]
			headers := append([]string(nil), m.config.MessageHeaders...)
			m.request++
			m.loading = true
			request := m.request
			return m, func() tea.Msg {
				reader, err := loadMessageReader(profile, message, headers)
				return messageLoadedMsg{request: request, reader: reader, err: err}
			}
		}
	case key.Text == "e" && m.showingDrafts:
		if path := m.draftPaths[m.rows[m.mailCursor].Node]; path != "" {
			return m, m.editor(path)
		}
	}
	m.ensureMailVisible()
	return m, nil
}

func (m Model) readerKey(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.isLeader(key) {
		m.menu, m.menuPath = "root", nil
		return m, nil
	}
	if key.Code == tea.KeyEscape || key.Text == "q" {
		m.reader = nil
		return m, nil
	}
	_, height := m.readerDimensions()
	switch {
	case key.Text == "j" || key.Code == tea.KeyDown:
		m.reader.scroll(1, height)
		m.pendingG = false
	case key.Text == "k" || key.Code == tea.KeyUp:
		m.reader.scroll(-1, height)
		m.pendingG = false
	case key.Mod.Contains(tea.ModCtrl) && key.Code == 'd':
		m.reader.scroll(max(1, height/2), height)
	case key.Mod.Contains(tea.ModCtrl) && key.Code == 'u':
		m.reader.scroll(-max(1, height/2), height)
	case key.Code == tea.KeyPgDown:
		m.reader.scroll(height, height)
	case key.Code == tea.KeyPgUp:
		m.reader.scroll(-height, height)
	case key.Text == "G":
		m.reader.offset = m.reader.maxOffset(height)
	case key.Text == "g" && m.pendingG:
		m.reader.offset = 0
		m.pendingG = false
	case key.Text == "g":
		m.pendingG = true
	}
	return m, nil
}

func (m Model) readerDimensions() (width, height int) {
	popupWidth := max(20, m.width*9/10)
	popupHeight := max(8, m.height*9/10)
	width = max(8, popupWidth-6)
	height = max(3, popupHeight-5)
	return width, height
}

func (m *Model) rebuildRows() {
	selected := (*lorekit.ThreadNode)(nil)
	if m.mailCursor >= 0 && m.mailCursor < len(m.rows) {
		selected = m.rows[m.mailCursor].Node
	}
	m.rows = flattenRootsOrdered(m.roots, m.sortMode, m.reverse, m.collapsed)
	m.mailCursor = min(m.mailCursor, max(0, len(m.rows)-1))
	for i, row := range m.rows {
		if row.Node == selected {
			m.mailCursor = i
			break
		}
	}
	m.ensureMailVisible()
}

func (m Model) mailPageSize() int { return max(1, m.height-4) }

func (m *Model) ensureMailVisible() {
	if m.mailCursor < m.mailOffset {
		m.mailOffset = m.mailCursor
	}
	if m.mailCursor >= m.mailOffset+m.mailPageSize() {
		m.mailOffset = m.mailCursor - m.mailPageSize() + 1
	}
	m.mailOffset = max(0, min(m.mailOffset, max(0, len(m.rows)-m.mailPageSize())))
}

func (m Model) editor(path string) tea.Cmd {
	editPath, err := prepareDraftEditor(path)
	if err != nil {
		return func() tea.Msg { return editorFinishedMsg{path: path, err: err} }
	}
	command := append([]string(nil), m.config.Editor...)
	if len(command) == 0 {
		command = []string{"vi"}
	}
	cmd := exec.Command(command[0], append(command[1:], editPath)...)
	return tea.ExecProcess(cmd, func(editorErr error) tea.Msg {
		defer os.Remove(editPath)
		err := finishDraftEditor(path, editPath, editorErr)
		return editorFinishedMsg{path: path, err: err}
	})
}

func (m Model) View() tea.View {
	styles := m.theme.Styles()
	content := m.render()
	// Popups are clipped to the screen before they are composited: a popup
	// taller or wider than the terminal makes the whole frame outgrow the
	// terminal, which is what lets a repaint leave rows behind.
	if m.help {
		content = overlayCenter(content, fitPopup(styles.Popup.Render(styles.PopupTitle.Render("NEOLORE KEYS")+"\n\n"+styles.Help.Render(helpText)), m.width, m.height))
	}
	if m.searchHelp {
		content = overlayCenter(content, fitPopup(styles.Popup.Render(styles.PopupTitle.Render("SEARCH SYNTAX")+"\n\n"+styles.Help.Render(searchSyntaxHelp)), m.width, m.height))
	}
	if m.reader != nil {
		content = overlayCenter(content, fitPopup(m.renderReader(), m.width, m.height))
	}
	content = styles.App.Render(content)
	if m.width > 0 && m.height > 0 {
		// Every cell of the terminal belongs to the frame. A frame that is a
		// line short (or a column wide) makes the renderer wrap or erase cells
		// it never drew, so hold the frame to the exact terminal size.
		content = fitScreen(content, m.width, m.height)
	}
	view := tea.NewView(content)
	view.AltScreen = true
	// Incremental repaints erase cells with the terminal's default background.
	// Keep those erases consistent with the explicitly styled application cells.
	view.BackgroundColor = styles.App.GetBackground()
	view.WindowTitle = "neolore"
	return view
}

func (m Model) bodyHeight() int {
	searchHeight := 0
	if m.searchActive {
		searchHeight = lipgloss.Height(m.renderSearchPanel())
	}
	menuHeight := 0
	if m.menu != "" {
		menuHeight = lipgloss.Height(m.renderWhichKey())
	}
	return max(1, m.height-searchHeight-1-max(1, menuHeight))
}

func (m Model) render() string {
	styles := m.theme.Styles()
	searchPanel := ""
	searchHeight := 0
	if m.searchActive {
		searchPanel = m.renderSearchPanel()
		searchHeight = lipgloss.Height(searchPanel)
	}
	menuPanel := ""
	menuHeight := 0
	if m.menu != "" {
		menuPanel = m.renderWhichKey()
		menuHeight = lipgloss.Height(menuPanel)
	}
	bottomHeight := 1 + max(1, menuHeight) // status plus key bar or which-key panel
	bodyHeight := max(1, m.height-searchHeight-bottomHeight)
	mailWidth := m.width
	var lines []string
	if m.sidebar {
		// The sidebar, its separator and the mail pane have to add up to the
		// frame width; otherwise the row is wider than the terminal and the
		// terminal wraps it onto the next physical line.
		sidebarWidth := min(30, max(18, m.width/4))
		mailWidth = m.width - sidebarWidth - 3
		if mailWidth < 10 {
			sidebarWidth = max(4, m.width-13)
			mailWidth = max(1, m.width-sidebarWidth-3)
		}
		sidebar := m.renderSidebar(sidebarWidth, bodyHeight)
		mail := m.renderMail(mailWidth, bodyHeight)
		for i := 0; i < bodyHeight; i++ {
			lines = append(lines, sidebar[i]+styles.Border.Render(" │ ")+mail[i])
		}
	} else {
		mail := m.renderMail(mailWidth, bodyHeight)
		lines = append(lines, mail...)
	}
	status := m.status
	if m.loading {
		status = "loading… " + status
	}
	if m.searchActive {
		lines = append(lines, searchPanel)
	}
	lines = append(lines, styles.StatusBar.Render(fitColumn(" "+status, m.width)))
	if m.menu != "" {
		lines = append(lines, menuPanel)
	} else {
		lines = append(lines, m.renderKeyBar(m.width))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderSidebar(width, height int) []string {
	styles := m.theme.Styles()
	lines := []string{styles.SidebarTitle.Render(fitLine(" PROFILES", width))}
	for i := 0; i < height-1; i++ {
		index := i
		if index >= len(m.entries) {
			lines = append(lines, styles.Sidebar.Render(fitLine("", width)))
			continue
		}
		entry := m.entries[index]
		label := entry.label
		switch entry.kind {
		case profileRow:
			label = "▾ " + label
		case viewRow:
			label = "   " + label
		case draftsRow, sentRow:
			label = "   " + label
		}
		active := m.focus == sidebarPane && index == m.sidebarCursor
		if active {
			label = "▶" + label
		} else {
			label = " " + label
		}
		line := fitColumn(label, width)
		if active {
			line = styles.SidebarSelected.Render(line)
		} else {
			line = styles.Sidebar.Render(line)
		}
		lines = append(lines, line)
	}
	return lines
}

func (m Model) renderMail(width, height int) []string {
	styles := m.theme.Styles()
	fromWidth := min(24, max(10, width/5))
	dateWidth, replyWidth := 9, 10
	// A fixed Tags column ahead of the subject keeps subjects aligned and makes
	// tags easy to spot while scanning. It is followed by a single space rather
	// than a drawn rule, so the column reads as part of the subject area.
	tagsWidth, tagGap := 0, 0
	if m.tagsColumnVisible() {
		tagsWidth, tagGap = tagColumnWidth, 1
	}
	subjectWidth := max(5, width-fromWidth-dateWidth-replyWidth-9-tagsWidth-tagGap)
	header := fitColumn("Subject", subjectWidth) + " │ " + fitColumn("From", fromWidth) + " │ " + fitColumn("Started", dateWidth) + " │ " + fitColumn("Last Reply", replyWidth)
	if tagsWidth > 0 {
		header = fitColumn("Tags", tagsWidth) + " " + header
	}
	lines := []string{styles.ThreadHeader.Render(fitLine(header, width))}
	for i := 0; i < height-1; i++ {
		index := m.mailOffset + i
		if index >= len(m.rows) {
			lines = append(lines, styles.ThreadList.Render(fitLine("", width)))
			continue
		}
		row := m.rows[index]
		subject := sanitizeCell(firstSubject(row.Node))
		prefix := strings.Repeat("  ", row.Depth)
		if len(row.Node.Children) > 0 {
			if m.collapsed[row.Node] {
				prefix += "▸ "
			} else {
				prefix += "▾ "
			}
		} else if row.Depth > 0 {
			prefix += "└─ "
		}
		active := m.focus == mailPane && index == m.mailCursor
		if active {
			prefix = "▶" + prefix
		} else {
			prefix = " " + prefix
		}
		from := ""
		if message := firstMessage(row.Node); message != nil {
			from = message.From
		}
		// Cells are assembled from plain segments so tag glyphs carry only a
		// foreground color; truncation and padding therefore never have to parse
		// escape sequences, and the row style still supplies the selection
		// background behind the glyphs.
		cell := make([]lineSegment, 0, 8)
		if tagsWidth > 0 {
			cell = append(cell, padSegments(truncateSegments(m.tagColumnSegments(row.Node), tagsWidth), tagsWidth)...)
			cell = append(cell, lineSegment{text: " "})
		}
		cell = append(cell, padSegments(truncateSegments(m.subjectSegments(prefix, subject), subjectWidth), subjectWidth)...)
		cell = append(cell, lineSegment{text: " │ " + fitColumn(from, fromWidth) + " │ " + fitColumn(relativeTime(row.Started, m.now()), dateWidth) + " │ " + fitColumn(relativeTime(row.LastReply, m.now()), replyWidth)})
		style := styles.ThreadList
		if active {
			style = styles.ThreadSelected
		}
		lines = append(lines, renderSegments(padSegments(truncateSegments(cell, width), width), style))
	}
	return lines
}

func (m Model) renderReader() string {
	styles := m.theme.Styles()
	width, height := m.readerDimensions()
	title := styles.PopupTitle.Render(fitColumn(" "+m.reader.title, width))
	body := m.reader.render(width, height, styles)
	return styles.Popup.Render(title + "\n" + body)
}

func (m Model) renderKeyBar(width int) string {
	styles := m.theme.Styles()
	parts := [][2]string{{"space", " menu  "}, {"space s", " search  "}, {"ctrl+b", " sidebar  "}, {"tab", " panes  "}, {"j/k", " move  "}, {"enter", " open  "}, {"?", " help  "}, {"q", " quit"}}
	var line strings.Builder
	used := 0
	for _, part := range parts {
		cell := styles.ActionKey.Render(part[0]) + styles.KeyBar.Render(part[1])
		cellWidth := lipgloss.Width(cell)
		if used > 0 && used+cellWidth > width {
			break
		}
		line.WriteString(cell)
		used += cellWidth
	}
	if padding := width - used; padding > 0 {
		line.WriteString(styles.KeyBar.Render(strings.Repeat(" ", padding)))
	}
	return line.String()
}

func (m Model) renderWhichKey() string {
	styles := m.theme.Styles()
	breadcrumb := m.menu
	menuItems := m.whichKeyItems()
	columns := min(3, max(1, m.width/35))
	rows := (len(menuItems) + columns - 1) / columns
	columnWidth := max(12, (m.width-2)/columns)
	lines := make([]string, 0, rows+1)
	for row := 0; row < rows; row++ {
		var line strings.Builder
		for column := 0; column < columns; column++ {
			index := column*rows + row
			if index >= len(menuItems) {
				continue
			}
			item := menuItems[index]
			key := fitColumn(item.label, 2)
			if item.tag {
				// Tag keys are always one column wide; padding them only adds a gap.
				key = item.label
			}
			description := fitColumn(item.description, max(1, columnWidth-7))
			keyStyle := styles.PopupActionKey
			if item.tagColor != "" {
				// A tag glyph keeps its own color so the picker matches the list rows.
				keyStyle = keyStyle.Foreground(lipgloss.Color(item.tagColor))
			}
			separator := " → "
			if item.tag {
				// Tag entries read glyph - name, then the state on the selection.
				separator = " - "
			}
			cell := keyStyle.Render(key) + styles.WhichKeyArrow.Render(separator) + styles.PopupDescription.Render(description)
			line.WriteString(cell)
			if padding := columnWidth - lipgloss.Width(cell); padding > 0 {
				line.WriteString(styles.WhichKeyPanel.Render(strings.Repeat(" ", padding)))
			}
		}
		lines = append(lines, line.String())
	}
	if current := m.currentMenuNode(); current != nil && len(m.menuPath) > 0 && current.description != "" {
		breadcrumb = current.description
	}
	leader := strings.ToUpper(m.leader)
	if m.leader == "space" {
		leader = "SPC"
	}
	lines = append(lines, styles.WhichKeyFooter.Render(fitColumn(leader+"- neolore "+breadcrumb+"  ·  esc close", m.width-2)))
	return styles.WhichKeyPanel.Padding(0, 1).Width(m.width).Render(strings.Join(lines, "\n"))
}

func overlayCenter(base, popup string) string {
	width, height := 0, strings.Count(base, "\n")+1
	for _, line := range strings.Split(base, "\n") {
		width = max(width, lipgloss.Width(line))
	}
	x := max(0, (width-lipgloss.Width(popup))/2)
	y := max(0, (height-lipgloss.Height(popup))/2)
	root := lipgloss.NewLayer(base)
	root.AddLayers(lipgloss.NewLayer(popup).X(x).Y(y))
	return lipgloss.NewCompositor(root).Render()
}

func fitColumn(value string, width int) string {
	value = sanitizeCell(value)
	return fitLine(value, width)
}

// fitPopup clips a popup to the screen so compositing it cannot make the frame
// larger than the terminal. Clipping is ANSI aware; truncating the rendered
// string by runes could cut an escape sequence in half.
func fitPopup(popup string, width, height int) string {
	if width <= 0 || height <= 0 {
		return popup
	}
	popup = lipgloss.NewStyle().MaxWidth(width).MaxHeight(height).Render(popup)
	return popup
}

// sanitizeCell makes a value safe to place in one terminal cell: newlines and
// carriage returns become spaces, and control characters (notably tabs, which
// would make the terminal jump to its next tab stop while the frame accounting
// still counts a single cell) are replaced rather than written out.
func sanitizeCell(value string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t', r < 0x20, r == 0x7f, r >= 0x80 && r <= 0x9f:
			return ' '
		default:
			return r
		}
	}, value)
}

// lineSegment is a run of plain text with an optional foreground color. Text is
// kept unstyled while a line is assembled, so width fitting never splits an
// escape sequence; styling is applied once, per segment, at the end.
type lineSegment struct {
	text  string
	color string
}

func segmentsWidth(segments []lineSegment) int {
	width := 0
	for _, segment := range segments {
		width += lipgloss.Width(segment.text)
	}
	return width
}

// truncateSegments keeps leading segments that fit width, trimming the runes of
// the segment that straddles the boundary.
func truncateSegments(segments []lineSegment, width int) []lineSegment {
	if width <= 0 {
		return nil
	}
	kept := make([]lineSegment, 0, len(segments))
	used := 0
	for _, segment := range segments {
		available := width - used
		if available <= 0 {
			break
		}
		if lipgloss.Width(segment.text) <= available {
			kept = append(kept, segment)
			used += lipgloss.Width(segment.text)
			continue
		}
		text := segment.text
		for lipgloss.Width(text) > available && text != "" {
			runes := []rune(text)
			text = string(runes[:len(runes)-1])
		}
		kept = append(kept, lineSegment{text: text, color: segment.color})
		break
	}
	return kept
}

// padSegments fills a row to width, extending the last plain segment so the
// padding inherits the row style (and thus the selection background).
func padSegments(segments []lineSegment, width int) []lineSegment {
	padding := width - segmentsWidth(segments)
	if padding <= 0 {
		return segments
	}
	last := len(segments) - 1
	if last >= 0 && segments[last].color == "" {
		segments[last].text += strings.Repeat(" ", padding)
		return segments
	}
	return append(segments, lineSegment{text: strings.Repeat(" ", padding)})
}

// renderSegments applies styling once per run of same-coloured segments, so a
// row without tag glyphs emits a single styled run instead of one per cell.
func renderSegments(segments []lineSegment, style lipgloss.Style) string {
	var out strings.Builder
	var run strings.Builder
	runColor := ""
	flush := func() {
		if run.Len() == 0 {
			return
		}
		if runColor == "" {
			out.WriteString(style.Render(run.String()))
		} else {
			out.WriteString(style.Foreground(lipgloss.Color(runColor)).Render(run.String()))
		}
		run.Reset()
	}
	for _, segment := range segments {
		if segment.text == "" {
			continue
		}
		if segment.color != runColor {
			flush()
			runColor = segment.color
		}
		run.WriteString(segment.text)
	}
	flush()
	return out.String()
}

// subjectSegments lays out the tree indent and the subject for the subject
// column.
func (m Model) subjectSegments(prefix, subject string) []lineSegment {
	segments := make([]lineSegment, 0, 2)
	if prefix != "" {
		segments = append(segments, lineSegment{text: prefix})
	}
	return append(segments, lineSegment{text: subject})
}

func fitLine(value string, width int) string {
	if width <= 0 {
		return ""
	}
	for lipgloss.Width(value) > width {
		runes := []rune(value)
		if len(runes) == 0 {
			break
		}
		value = string(runes[:len(runes)-1])
	}
	if padding := width - lipgloss.Width(value); padding > 0 {
		value += strings.Repeat(" ", padding)
	}
	return value
}

func fitScreen(content string, width, height int) string {
	if height <= 0 {
		return ""
	}
	lines := strings.Split(content, "\n")
	for len(lines) < height {
		lines = append(lines, "")
	}
	lines = lines[:height]
	for i := range lines {
		lines[i] = fitLine(lines[i], width)
	}
	return strings.Join(lines, "\n")
}

const helpText = `space        which-key menu (then s to search, S to sort, T to tag)
ctrl+b       toggle profile sidebar
tab          switch sidebar/mail focus
j/k, arrows  move selection
gg / G       first / last message
ctrl+u/d     half-page up/down
h / l        collapse / expand thread
enter        open profile/view/draft or read message
e            edit selected draft
space T      tag menu: press a glyph to toggle it
space        draft actions when a saved draft is selected
u            sort roots by last reply (default)
r            sort roots by root message date
R            reload current view
ctrl+b       hide sidebar for a wider mail list
?            toggle this help
q, ctrl+c    quit

Profiles, saved views, fetching, sending, custom menu actions, the editor, and
semantic UI styles are defined in <platform config>/neolore/init.lua. Use
defkey()/defgroup() to extend menus; custom actions can run sh() commands.
Drafts are opened with
tea.ExecProcess so the editor gets the terminal until it exits. In the editor,
--- on its own line separates headers from the body. After editing, the draft
is selected and the send/edit/save/discard menu opens automatically.`
