package neolore

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

type menuNode struct {
	key         string
	description string
	action      string
	custom      bool
	children    []*menuNode
}

type whichKeyItem struct {
	label       string
	description string
	node        *menuNode
	tag         bool
	tagColor    string
}

type whichKeyActionFinishedMsg struct {
	description string
	status      string
	action      string
	err         error
}

func (n *menuNode) child(key string) *menuNode {
	for _, child := range n.children {
		if child.key == key {
			return child
		}
	}
	return nil
}

func (n *menuNode) isAction() bool {
	return n.action != "" || n.custom
}

func defaultMenus() map[string]*menuNode {
	return map[string]*menuNode{
		"root": {children: []*menuNode{
			{key: "r", description: "reply", children: []*menuNode{
				{key: "a", description: "reply all", action: "reply-all"},
				{key: "s", description: "directly to sender", action: "reply-sender"},
			}},
			{key: "f", description: "forward", action: "forward"},
			{key: "F", description: "fetch + index", action: "fetch"},
			{key: "s", description: "search", action: "search"},
			{key: "S", description: "sort", children: []*menuNode{
				{key: "l", description: "by latest reply", action: "sort-last"},
				{key: "f", description: "by first message", action: "sort-root"},
				{key: "r", description: "reverse order", action: "sort-reverse"},
			}},
			{key: "v", description: "views / sidebar", action: "sidebar"},
			// The tag picker is its own menu; this action opens it so replacing
			// menu_root cannot make tags unreachable.
			{key: "T", description: "tags", action: tagMenuName},
			{key: "?", description: "help", action: "help"},
			{key: "q", description: "quit", action: "quit"},
		}},
		"draft": {children: []*menuNode{
			{key: "s", description: "send", action: "send-draft"},
			{key: "e", description: "edit", action: "edit-draft"},
			{key: "q", description: "save as draft", action: "save-draft"},
			{key: "d", description: "discard message", action: "discard-draft"},
		}},
	}
}

func buildMenus(definitions map[string]lorekit.MenuDefinition, tagDefs []TagDef) (map[string]*menuNode, error) {
	menus := defaultMenus()
	menus[tagMenuName] = tagMenu(tagDefs)
	for name, definition := range definitions {
		if name != "root" && name != "draft" && name != tagMenuName {
			return nil, fmt.Errorf("unknown menu %q", name)
		}
		if definition.Replace {
			if name == tagMenuName {
				return nil, fmt.Errorf("menu tags is generated from the tags table and cannot be replaced; use defkey to add entries")
			}
			menus[name] = &menuNode{}
		}
		for _, binding := range definition.Bindings {
			if err := applyMenuBinding(menus[name], binding); err != nil {
				return nil, fmt.Errorf("menu %s %q: %w", name, lorekit.FormatKeySequence(binding.Sequence), err)
			}
		}
	}
	return menus, nil
}

func applyMenuBinding(root *menuNode, binding lorekit.MenuBinding) error {
	if len(binding.Sequence) == 0 {
		return fmt.Errorf("empty key sequence")
	}
	current := root
	for i, key := range binding.Sequence {
		if current.isAction() {
			return fmt.Errorf("prefix %q is already an action", lorekit.FormatKeySequence(binding.Sequence[:i]))
		}
		child := current.child(key)
		if child == nil {
			child = &menuNode{key: key}
			current.children = append(current.children, child)
		}
		current = child
	}
	if binding.Group {
		if current.isAction() {
			return fmt.Errorf("already an action")
		}
		current.description = binding.Description
		return nil
	}
	if len(current.children) != 0 {
		return fmt.Errorf("is a prefix of another binding")
	}
	current.action, current.custom = binding.Action, binding.Action == ""
	current.description = binding.Description
	if current.description == "" {
		current.description = "action"
	}
	return nil
}

func keySequenceToken(key tea.KeyPressMsg) string {
	if key.Text == " " {
		return "space"
	}
	if key.Text != "" && !key.Mod.Contains(tea.ModCtrl) && !key.Mod.Contains(tea.ModAlt) &&
		!key.Mod.Contains(tea.ModMeta) && !key.Mod.Contains(tea.ModHyper) && !key.Mod.Contains(tea.ModSuper) {
		return key.Text
	}
	return key.Keystroke()
}

func keySequenceLabel(key string) string {
	switch key {
	case "space":
		return "SPC"
	case "enter":
		return "RET"
	case "backspace":
		return "BS"
	case "esc":
		return "ESC"
	}
	if len([]rune(key)) == 1 {
		return key
	}
	return "<" + key + ">"
}

func (m Model) currentMenuNode() *menuNode {
	node := m.menus[m.menu]
	for _, key := range m.menuPath {
		if node == nil {
			return nil
		}
		node = node.child(key)
	}
	return node
}

// whichKeyItems reads the same tree used for dispatch. Empty groups are not
// displayed and cannot be entered.
func (m Model) whichKeyItems() []whichKeyItem {
	current := m.currentMenuNode()
	if current == nil {
		return nil
	}
	items := make([]whichKeyItem, 0, len(current.children))
	for _, child := range current.children {
		if !child.isAction() && len(child.children) == 0 {
			continue
		}
		item := whichKeyItem{label: keySequenceLabel(child.key), description: child.description, node: child}
		if glyph, ok := tagActionGlyph(child.action); ok {
			item.label, item.tag, item.tagColor = tagMenuLabel(glyph), true, m.tagColors[glyph]
			item.description = child.description + "  off"
			if len(m.rows) > 0 && m.mailCursor >= 0 && m.mailCursor < len(m.rows) &&
				hasTag(m.tagsFor(m.rows[m.mailCursor].Node), glyph) {
				item.description = child.description + "  on"
			}
		}
		items = append(items, item)
	}
	return items
}

func (m Model) dispatchWhichKey(item whichKeyItem) (tea.Model, tea.Cmd) {
	if item.node.custom {
		sequence := append(append([]string(nil), m.menuPath...), item.node.key)
		return m.runCustomWhichKeyAction(item, sequence)
	}
	return m.performMenuAction(item.node.action)
}

func (m Model) performMenuAction(action string) (tea.Model, tea.Cmd) {
	m.menu = ""
	m.menuPath = nil
	switch action {
	case "reply-all", "reply-sender", "forward":
		return m.startDraftCreation(action)
	case "fetch":
		return m.startFetch()
	case "search":
		return m.beginSearch()
	case "sidebar":
		m.sidebar, m.focus = true, sidebarPane
	case "help":
		m.help = true
	case "quit":
		return m, tea.Quit
	case "send-draft":
		return m.sendSelectedDraft()
	case "edit-draft":
		return m.editSelectedDraft()
	case "save-draft":
		return m.saveSelectedDraft()
	case "discard-draft":
		return m.discardSelectedDraft()
	case "sort-last":
		m.sortMode = SortLastReply
	case "sort-root":
		m.sortMode = SortRootDate
	case "sort-reverse":
		m.reverse = !m.reverse
	case tagMenuName:
		if tag := m.menus[tagMenuName]; tag == nil || len(tag.children) == 0 {
			m.status = "no tags configured; add a tags table to init.lua"
			break
		}
		m.menu, m.menuPath = tagMenuName, nil
	default:
		if glyph, ok := tagActionGlyph(action); ok {
			return m.toggleTag(glyph)
		}
		m.status = "unknown menu action: " + action
		return m, nil
	}
	if strings.HasPrefix(action, "sort-") {
		m.rebuildRows()
		m.status = fmt.Sprintf("%s · %d threads · %s · %s", m.activeTitle, len(m.roots), m.sortMode, sortDirection(m.reverse))
	}
	return m, nil
}

func (m Model) runCustomWhichKeyAction(item whichKeyItem, sequence []string) (tea.Model, tea.Cmd) {
	menu := m.menu
	m.menu = ""
	m.menuPath = nil
	if m.config == nil || m.config.Runtime == nil {
		m.status = item.description + ": Lua runtime is unavailable"
		return m, nil
	}
	if m.loading {
		m.status = "another operation is already running"
		return m, nil
	}
	selection, err := m.selectedMessageActionContext()
	if err != nil {
		m.status = err.Error()
		return m, nil
	}
	m.loading = true
	m.status = item.description + "…"
	runtime := m.config.Runtime
	return m, func() tea.Msg {
		result, err := runtime.RunMenuAction(menu, sequence, selection)
		return whichKeyActionFinishedMsg{description: item.description, status: result.Status, action: result.Action, err: err}
	}
}

// selectedMessageActionContext resolves flag-only maildir renames and captures
// the selection before an asynchronous callback starts.
func (m Model) selectedMessageActionContext() (lorekit.MessageActionContext, error) {
	profile := m.profiles[m.activeProfile]
	selection := lorekit.MessageActionContext{Profile: m.activeProfile, Maildir: profile.Maildir, Kind: "mail"}
	if m.showingDrafts {
		path, err := m.selectedDraftPath()
		if err != nil {
			return selection, err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return selection, err
		}
		message, err := lorekit.MailFromRaw(raw)
		if err != nil {
			return selection, err
		}
		selection.Kind, selection.Path, selection.Mail, selection.Raw = "draft", path, message, raw
		selection.Filename, _ = filepath.Rel(profile.Maildir, path)
		return selection, nil
	}

	message, err := m.selectedMessage()
	if err != nil {
		return selection, err
	}
	parsed, err := lorekit.ReadRawMessage(profile.Maildir, message.Filename)
	if err != nil {
		return selection, err
	}
	raw, err := os.ReadFile(parsed.Filename)
	if err != nil {
		return selection, err
	}
	selection.Path, selection.Filename = parsed.Filename, message.Filename
	selection.Mail, selection.Raw = parsed.Mail, raw
	return selection, nil
}
