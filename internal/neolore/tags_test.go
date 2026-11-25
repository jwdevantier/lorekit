package neolore

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

var ansiEscape = regexp.MustCompile("\x1b\\[[0-9;]*m")

func plainText(line string) string { return ansiEscape.ReplaceAllString(line, "") }

func taggedModel(t *testing.T) Model {
	t.Helper()
	config := &Config{
		Profiles: map[string]lorekit.ResolvedProfile{
			"test": {Label: "test", Name: "Test", Email: "test@example", Maildir: t.TempDir()},
		},
		Editor: []string{"true"},
		Tags:   []TagDef{{Glyph: '!', Color: "#E06C60"}, {Glyph: 'T', Color: "#7FA6D8", Label: "todo"}},
	}
	m := NewModel(config)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 25})
	m = updated.(Model)
	root := testNode("root", "subject", "Alice <alice@example>", 10)
	root.Children = []*lorekit.ThreadNode{testNode("child", "Re: subject", "Bob <bob@example>", 30, "root")}
	updated, _ = m.Update(threadsLoadedMsg{request: 1, roots: []*lorekit.ThreadNode{root}})
	m = updated.(Model)
	m.now = func() time.Time { return time.Unix(100, 0) }
	m.focus = mailPane
	return m
}

func TestBuildTagDefsKeepsOrderAndValidatesWidth(t *testing.T) {
	defs, err := BuildTagDefs([]lorekit.TagDefinition{
		{Glyph: 'T', Color: "#7FA6D8", Label: "todo"},
		{Glyph: '!', Color: "#E06C60"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 2 || defs[0].Glyph != 'T' || defs[1].Glyph != '!' {
		t.Fatalf("declaration order not preserved: %#v", defs)
	}
	if tagDescription(defs[0]) != "todo" || tagDescription(defs[1]) != "!" {
		t.Fatalf("picker descriptions: %q %q", tagDescription(defs[0]), tagDescription(defs[1]))
	}
	if _, err := BuildTagDefs([]lorekit.TagDefinition{{Glyph: '世', Color: "#fff"}}); err == nil || !strings.Contains(err.Error(), "one column") {
		t.Fatalf("wide glyph error = %v", err)
	}
}

func TestSegmentsTruncatePadAndRender(t *testing.T) {
	segments := []lineSegment{{text: "ab"}, {text: "!", color: "#E06C60"}, {text: "subject"}}
	if got := truncateSegments(segments, 2); segmentsWidth(got) != 2 || got[len(got)-1].color != "" {
		t.Fatalf("truncated = %#v", got)
	}
	if got := truncateSegments(segments, 3); segmentsWidth(got) != 3 || got[1].color != "#E06C60" {
		t.Fatalf("partial segment truncation = %#v", got)
	}
	padded := padSegments([]lineSegment{{text: "ab", color: "#E06C60"}}, 5)
	if segmentsWidth(padded) != 5 || padded[len(padded)-1].color != "" {
		t.Fatalf("padding must use the row style, got %#v", padded)
	}
	rendered := renderSegments([]lineSegment{{text: "!", color: "#E06C60"}, {text: "x"}}, lipgloss.NewStyle())
	if !strings.Contains(rendered, "38;2;224;108;96") || plainText(rendered) != "!x" {
		t.Fatalf("rendered = %q", rendered)
	}
}

func TestTagMenuTogglesAndPersists(t *testing.T) {
	m := taggedModel(t)
	maildir := m.profiles["test"].Maildir

	m, _ = pressModel(t, m, "space")
	if m.menu != "root" {
		t.Fatalf("menu = %q", m.menu)
	}
	m, _ = pressModel(t, m, "T")
	items := m.whichKeyItems()
	if len(items) != 2 || !items[0].tag || items[0].label != "!" || items[0].tagColor != "#E06C60" {
		t.Fatalf("tag picker items = %#v", items)
	}
	if items[0].description != "!  off" || items[1].description != "todo  off" {
		t.Fatalf("picker descriptions = %q %q", items[0].description, items[1].description)
	}
	m, _ = pressModel(t, m, "!")
	if m.tags["root"] != "!" || !strings.Contains(m.status, "tags !") {
		t.Fatalf("tags = %v status = %q", m.tags, m.status)
	}

	db, err := lorekit.OpenTags(maildir)
	if err != nil {
		t.Fatal(err)
	}
	tags, err := lorekit.LoadTags(context.Background(), db)
	db.Close()
	if err != nil || tags["root"] != "!" {
		t.Fatalf("stored tags = %v err=%v", tags, err)
	}

	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "T")
	if items := m.whichKeyItems(); items[0].description != "!  on" {
		t.Fatalf("picker does not reflect the stored tag: %#v", items)
	}
	m, _ = pressModel(t, m, "!")
	if m.tags["root"] != "" || !strings.Contains(m.status, "no tags") {
		t.Fatalf("tags = %v status = %q", m.tags, m.status)
	}
	db, err = lorekit.OpenTags(maildir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tags, err = lorekit.LoadTags(context.Background(), db)
	if err != nil || len(tags) != 0 {
		t.Fatalf("stored tags after untag = %v err=%v", tags, err)
	}
}

func TestRenderMailShowsTagsColumn(t *testing.T) {
	m := taggedModel(t)
	m.tags["root"] = "!T"
	m.tags["child"] = "?" // undefined glyph keeps the row foreground
	lines := m.renderMail(80, 10)
	for i, line := range lines {
		if width := lipgloss.Width(line); width != 80 {
			t.Fatalf("line %d width = %d", i, width)
		}
	}
	if header := plainText(lines[0]); !strings.Contains(header, "Tags Subject") {
		t.Fatalf("header = %q", header)
	}
	root := plainText(lines[1])
	if !strings.Contains(root, "!T   ▶▾ subject") {
		t.Fatalf("tagged row = %q", root)
	}
	child := plainText(lines[2])
	if !strings.Contains(child, "?       └─ Re: subject") {
		t.Fatalf("undefined tag glyph row = %q", child)
	}
	if !strings.Contains(lines[1], "38;2;224;108;96") {
		t.Fatalf("first glyph lost its color: %q", lines[1])
	}
	if !strings.Contains(lines[1], "38;2;127;166;216") {
		t.Fatalf("second glyph lost its color: %q", lines[1])
	}
	// The selected row's background must continue behind the colored glyphs.
	if !strings.Contains(lines[1], "48;2;58;42;12") {
		t.Fatalf("selection background lost behind tags: %q", lines[1])
	}
}

func TestTagColumnShowsAtMostFourGlyphs(t *testing.T) {
	m := taggedModel(t)
	m.tags["root"] = "!T?a"   // four glyphs fill the column
	m.tags["child"] = "!T?ab" // the fifth glyph has nowhere to go
	lines := m.renderMail(80, 10)
	if root := plainText(lines[1]); !strings.Contains(root, "!T?a ") {
		t.Fatalf("four glyphs = %q", root)
	}
	child := plainText(lines[2])
	if !strings.Contains(child, "!T?a ") || strings.Contains(child, "!T?ab ") {
		t.Fatalf("overflowing glyphs = %q", child)
	}
}

func TestRenderMailTruncatesTaggedRows(t *testing.T) {
	m := taggedModel(t)
	m.tags["root"] = "!T"
	m.tags["child"] = "?"
	for _, width := range []int{12, 20, 40} {
		lines := m.renderMail(width, 10)
		for i, line := range lines {
			if got := lipgloss.Width(line); got != width {
				t.Fatalf("width %d line %d = %d (%q)", width, i, got, plainText(line))
			}
		}
	}
}

func TestTagMenuSurvivesRootMenuReplacement(t *testing.T) {
	runtime := lorekit.NewLuaRuntime(nil)
	if err := runtime.Load("return { profiles = {}, tags = { { \"!\", \"#E06C60\", \"important\" } } }"); err != nil {
		t.Fatal(err)
	}
	runtime.Close()
	definitions := map[string]lorekit.MenuDefinition{"root": {Replace: true, Bindings: []lorekit.MenuBinding{
		{Sequence: []string{"x"}, Description: "tags", Action: "tags"},
	}}}
	menus, err := buildMenus(definitions, []TagDef{{Glyph: '!', Color: "#E06C60", Label: "important"}})
	if err != nil {
		t.Fatal(err)
	}
	if root := menus["root"]; root.child("T") != nil {
		t.Fatal("replaced root kept the default tag binding")
	}
	if tag := menus[tagMenuName]; len(tag.children) != 1 || tag.children[0].action != tagActionPrefix+"!" {
		t.Fatalf("tag menu = %#v", tag)
	}

	m := taggedModel(t)
	m.menus = menus
	m.activeProfile = "test"
	m, _ = pressModel(t, m, "space")
	if item := m.currentMenuNode().child("x"); item == nil || item.action != "tags" {
		t.Fatalf("root action = %#v", item)
	}
	m, _ = pressModel(t, m, "x")
	if m.menu != tagMenuName || len(m.whichKeyItems()) != 1 {
		t.Fatalf("menu=%q items=%#v", m.menu, m.whichKeyItems())
	}
	if strings.Contains(m.status, "unknown menu action") {
		t.Fatalf("tags action is not dispatched: %q", m.status)
	}
}

func TestTagMenuRejectsReplacementButAcceptsDefkey(t *testing.T) {
	vm := lorekit.NewLuaRuntime(nil)
	defer vm.Close()
	config := "defkey(menu_tags, \"p\", function(ctx) return \"piped\" end, \"apply patch\")\n" +
		"return { profiles = {}, tags = { { \"!\", \"#E06C60\" } } }\n"
	if err := vm.Load(config); err != nil {
		t.Fatal(err)
	}
	definitions := vm.MenuDefinitions()
	tags := definitions["tags"]
	if tags.Replace || len(tags.Bindings) != 1 || tags.Bindings[0].Description != "apply patch" {
		t.Fatalf("tags bindings = %#v", tags)
	}
	menus, err := buildMenus(definitions, []TagDef{{Glyph: '!', Color: "#E06C60"}})
	if err != nil {
		t.Fatal(err)
	}
	if entries := len(menus[tagMenuName].children); entries != 2 {
		t.Fatalf("tags menu entries = %d", entries)
	}

	replacement := lorekit.NewLuaRuntime(nil)
	defer replacement.Close()
	replace := "setmenu(menu_tags, { { \"x\", actions.tags, \"tags\" } })"
	if err := replacement.Load(replace); err == nil || !strings.Contains(err.Error(), "generated from the tags table") {
		t.Fatalf("setmenu(menu_tags) error = %v", err)
	}
}
