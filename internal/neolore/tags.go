package neolore

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

// TagDef is one configured message tag. The glyph is the tag: it names the tag,
// it is what the tag database stores per message, and it is the key that toggles
// it. Color and the optional label are presentation and never leave the config,
// so restyling or describing a tag never rewrites stored assignments.
type TagDef = lorekit.TagDefinition

// tagActionPrefix marks which-key actions that toggle a tag. The glyph follows
// the prefix, which also lets the picker recover the color.
const tagActionPrefix = "toggle-tag:"

// tagMenuName is the menu holding the generated tag entries. It is a first-class
// menu (menu_tags in Lua) so replacing menu_root cannot make tags unreachable.
const tagMenuName = "tags"

// BuildTagDefs validates that every glyph occupies one terminal column and keeps
// the config's declaration order for the picker. Rendering order within a row
// comes from the stored glyph string, not from this order.
func BuildTagDefs(definitions []lorekit.TagDefinition) ([]TagDef, error) {
	defs := make([]TagDef, 0, len(definitions))
	for i, definition := range definitions {
		if lipgloss.Width(string(definition.Glyph)) != 1 {
			return nil, fmt.Errorf("tags[%d] glyph %q must occupy exactly one column", i+1, string(definition.Glyph))
		}
		defs = append(defs, definition)
	}
	return defs, nil
}

// tagDescription is the picker's description column: the label when the tag has
// one, otherwise the glyph itself, since the glyph is the tag's name.
func tagDescription(def TagDef) string {
	if def.Label != "" {
		return def.Label
	}
	return string(def.Glyph)
}

// tagMenu builds the which-key menu listing every configured tag. Each entry
// toggles that glyph on the selected message, so the picker doubles as the only
// tag UI: the glyph is both the choice and the label.
func tagMenu(defs []TagDef) *menuNode {
	menu := &menuNode{description: "tags"}
	if len(defs) == 0 {
		return menu
	}
	for _, def := range defs {
		menu.children = append(menu.children, &menuNode{
			key:         tagMenuKey(def.Glyph),
			description: tagDescription(def),
			action:      tagActionPrefix + string(def.Glyph),
		})
	}
	return menu
}

// tagMenuLabel is the picker's key column. Space is the only glyph that needs a
// readable stand-in.
func tagMenuLabel(glyph rune) string {
	if glyph == ' ' {
		return "SPC"
	}
	return string(glyph)
}

// hasTag reports whether a stored glyph string carries glyph.
func hasTag(glyphs string, glyph rune) bool {
	return lorekit.HasGlyph(glyphs, glyph)
}

// tagMenuKey is the keystroke that selects a glyph in the picker. Space is the
// only glyph whose key token is not the character itself.
func tagMenuKey(glyph rune) string {
	if glyph == ' ' {
		return "space"
	}
	return string(glyph)
}

func tagActionGlyph(action string) (rune, bool) {
	glyph, ok := strings.CutPrefix(action, tagActionPrefix)
	if !ok || len([]rune(glyph)) != 1 {
		return 0, false
	}
	return []rune(glyph)[0], true
}

// rowMessageID is the message a row displays. Ghost rows carry no message of
// their own, so tags follow the message whose subject the row shows.
func rowMessageID(node *lorekit.ThreadNode) string {
	if message := firstMessage(node); message != nil {
		return message.MessageID
	}
	return ""
}

// tagsFor returns the glyph string stored for the row's message.
func (m Model) tagsFor(node *lorekit.ThreadNode) string {
	id := rowMessageID(node)
	if id == "" {
		return ""
	}
	return m.tags[id]
}

// tagColumnWidth is the fixed width of the Tags column. At most that many
// glyphs are shown for a message; the rest stay stored and unrendered.
const tagColumnWidth = 4

// tagsColumnVisible hides the Tags column entirely until tags exist, either as
// configured glyphs or as stored assignments, so mail without tags keeps the
// width for the subject.
func (m Model) tagsColumnVisible() bool {
	return len(m.tagColors) > 0 || len(m.tags) > 0
}

// tagColumnSegments renders a row's glyphs for the Tags column. A glyph without
// a configured color keeps the row's foreground, so a tag whose definition was
// removed from the config stays visible instead of disappearing.
func (m Model) tagColumnSegments(node *lorekit.ThreadNode) []lineSegment {
	glyphs := []rune(m.tagsFor(node))
	if len(glyphs) > tagColumnWidth {
		glyphs = glyphs[:tagColumnWidth]
	}
	segments := make([]lineSegment, 0, len(glyphs))
	for _, glyph := range glyphs {
		segments = append(segments, lineSegment{text: string(glyph), color: m.tagColors[glyph]})
	}
	return segments
}

// toggleTag flips one glyph on the selected row: it rewrites the stored string,
// then the in-memory map. The index is untouched, so no thread cache is
// invalidated and no reload is needed.
func (m Model) toggleTag(glyph rune) (tea.Model, tea.Cmd) {
	if m.showingDrafts || m.showingSent {
		m.status = "tags apply to indexed mail"
		return m, nil
	}
	if m.mailCursor < 0 || m.mailCursor >= len(m.rows) {
		return m, nil
	}
	id := rowMessageID(m.rows[m.mailCursor].Node)
	if id == "" {
		m.status = "message has no Message-ID to tag"
		return m, nil
	}
	next := lorekit.ToggleGlyph(m.tags[id], glyph)
	db, err := lorekit.OpenTags(m.profiles[m.activeProfile].Maildir)
	if err != nil {
		m.status = "tags: " + err.Error()
		return m, nil
	}
	err = lorekit.SetTags(context.Background(), db, id, next)
	db.Close()
	if err != nil {
		m.status = "tags: " + err.Error()
		return m, nil
	}
	if m.tags == nil {
		m.tags = make(map[string]string)
	}
	if next == "" {
		delete(m.tags, id)
		m.status = fmt.Sprintf("%s · no tags", m.activeTitle)
	} else {
		m.tags[id] = next
		m.status = fmt.Sprintf("%s · tags %s", m.activeTitle, next)
	}
	return m, nil
}
