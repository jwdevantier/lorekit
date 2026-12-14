package neolore

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"lorebird.dev/lorekit/internal/lorekit"
)

func installMenuConfig(t *testing.T, m *Model, source string) {
	t.Helper()
	runtime := lorekit.NewLuaRuntime(nil)
	if err := runtime.Load(source); err != nil {
		t.Fatal(err)
	}
	menus, err := buildMenus(runtime.MenuDefinitions(), nil)
	if err != nil {
		t.Fatal(err)
	}
	m.config.Runtime = startTestLuaWorker(t, runtime)
	m.config.Menus = menus
	m.menus = menus
}

func TestCustomWhichKeyMessageAction(t *testing.T) {
	m := actionModel(t)
	installMenuConfig(t, &m, `
defgroup(menu_root, "b", "b4")
defkey(menu_root, "bb", function(ctx)
  assert(ctx.profile == "test")
  assert(ctx.kind == "mail")
  assert(ctx.filename == "cur/stable")
  assert(ctx.path:sub(-#"cur/stable:2,S") == "cur/stable:2,S")
  assert(ctx.id == "root")
  assert(ctx.mail.subject == "action")
  assert(ctx.raw:find("Message-ID: <root>", 1, true))
  return "b4 downloaded " .. ctx.id
end, "download patch with b4")
return {profiles = {}}
`)
	m, _ = pressModel(t, m, "space")
	if content := m.renderWhichKey(); !strings.Contains(content, "b4") {
		t.Fatal("custom group missing from which-key panel")
	}
	m, _ = pressModel(t, m, "b")
	if m.menu != "root" || len(m.menuPath) != 1 || m.menuPath[0] != "b" || !strings.Contains(m.renderWhichKey(), "download patch with b4") {
		t.Fatalf("nested menu=%q path=%v content=%q", m.menu, m.menuPath, m.renderWhichKey())
	}
	m, cmd := pressModel(t, m, "b")
	if cmd == nil || m.menu != "" || !m.loading {
		t.Fatalf("cmd=%v menu=%q loading=%v", cmd, m.menu, m.loading)
	}
	result := runCmdAs[whichKeyActionFinishedMsg](t, cmd)
	if result.err != nil || result.status != "b4 downloaded root" {
		t.Fatalf("result = %#v", result)
	}
	updated, _ := m.Update(result)
	m = updated.(Model)
	if m.loading || m.status != "b4 downloaded root" {
		t.Fatalf("loading=%v status=%q", m.loading, m.status)
	}
}

func TestCustomWhichKeyDraftAction(t *testing.T) {
	m, path := draftActionModel(t)
	installMenuConfig(t, &m, `
defkey(menu_drafts, "c", function(ctx)
  assert(ctx.kind == "draft")
  assert(ctx.id == "draft@id")
  assert(ctx.mail.headers["X-Custom"] == "preserved")
  assert(ctx.raw:find("Subject: draft", 1, true))
  return sh({"cat"}, {stdin = ctx.raw, cwd = "/tmp"})
end, "check draft")
return {profiles = {}}
`)
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "c")
	if cmd == nil {
		t.Fatal("custom draft action returned no command")
	}
	result := runCmdAs[whichKeyActionFinishedMsg](t, cmd)
	if result.err != nil {
		t.Fatal(result.err)
	}
	updated, _ := m.Update(result)
	m = updated.(Model)
	if m.status != "check draft: done" {
		t.Fatalf("status = %q", m.status)
	}
	if selection, err := m.selectedMessageActionContext(); err != nil || selection.Path != path || selection.Kind != "draft" {
		t.Fatalf("selection = %#v, err=%v", selection, err)
	}
}

func TestCustomWhichKeySearchAction(t *testing.T) {
	m := actionModel(t)
	installMenuConfig(t, &m, `
defkey(menu_root, "z", actions.search, "custom search")
return {profiles = {}}
`)
	m, _ = pressModel(t, m, "space")
	if content := m.renderWhichKey(); !strings.Contains(content, "custom search") {
		t.Fatal("search action missing from which-key panel")
	}
	m, cmd := pressModel(t, m, "z")
	if cmd == nil || !m.searchActive || m.menu != "" {
		t.Fatalf("cmd=%v active=%v menu=%q", cmd, m.searchActive, m.menu)
	}
}

func TestCustomWhichKeyOverridesBuiltinAndReportsFailure(t *testing.T) {
	m := actionModel(t)
	installMenuConfig(t, &m, `
defkey(menu_root, "f", function(ctx)
  return {ok = false, error = "external command failed"}
end, "custom forward")
return {profiles = {}}
`)
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "f")
	if cmd == nil {
		t.Fatal("override did not run")
	}
	if contents := drafts(t, m); len(contents) != 0 {
		t.Fatal("overridden forward still created a draft")
	}
	updated, _ := m.Update(runCmd(t, cmd))
	m = updated.(Model)
	if !strings.Contains(m.status, "external command failed") {
		t.Fatalf("status = %q", m.status)
	}
}

func TestWhichKeySpecialKeyAndBackspace(t *testing.T) {
	m := actionModel(t)
	installMenuConfig(t, &m, `
defgroup(menu_root, "b", "b4")
defkey(menu_root, "b<spc>c", function(ctx) return "special sequence" end)
defkey(menu_root, "<C-o>", function(ctx) return "opened" end, "open externally")
return {profiles = {}}
`)
	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "b")
	m, _ = pressModel(t, m, "backspace")
	if len(m.menuPath) != 0 {
		t.Fatal("backspace did not leave the group")
	}
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	m = updated.(Model)
	if cmd == nil {
		t.Fatal("ctrl+o binding did not run")
	}
	result := runCmdAs[whichKeyActionFinishedMsg](t, cmd)
	if result.err != nil || result.status != "opened" {
		t.Fatalf("result = %#v", result)
	}
	updated, _ = m.Update(result)
	m = updated.(Model)

	m, _ = pressModel(t, m, "space")
	m, _ = pressModel(t, m, "b")
	m, _ = pressModel(t, m, "space")
	m, cmd = pressModel(t, m, "c")
	if cmd == nil {
		t.Fatal("b<spc>c binding did not run")
	}
	result = runCmdAs[whichKeyActionFinishedMsg](t, cmd)
	if result.err != nil || result.status != "special sequence" {
		t.Fatalf("result = %#v", result)
	}
}

func TestMultilineActionFailureKeepsStatusSingleLine(t *testing.T) {
	m := actionModel(t)
	installMenuConfig(t, &m, `
defkey(menu_root, "x", function(ctx)
  return {ok = false, stderr = "Fetching thread...\nCould not find a git repository\n"}
end, "fetch patch")
return {profiles = {}}
`)
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "x")
	updated, _ := m.Update(runCmd(t, cmd))
	m = updated.(Model)
	if strings.ContainsAny(m.status, "\r\n") || !strings.Contains(m.status, "Could not find a git repository") {
		t.Fatalf("status = %q", m.status)
	}
	if lines := strings.Split(m.View().Content, "\n"); len(lines) != m.height {
		t.Fatalf("view has %d lines, want %d", len(lines), m.height)
	}
}

func TestWrappedBuiltinActionDispatchesInTUI(t *testing.T) {
	m := actionModel(t)
	installMenuConfig(t, &m, `
defkey(menu_root, "x", function(ctx)
  return actions.sort_reverse(ctx)
end, "custom reverse")
return {profiles = {}}
`)
	m, _ = pressModel(t, m, "space")
	m, cmd := pressModel(t, m, "x")
	result := runCmdAs[whichKeyActionFinishedMsg](t, cmd)
	if result.err != nil || result.action != "sort-reverse" {
		t.Fatalf("result = %#v", result)
	}
	updated, _ := m.Update(result)
	m = updated.(Model)
	if !m.reverse {
		t.Fatal("wrapped built-in action was not dispatched")
	}
}

func TestSetMenuReplacesOnlySelectedMenu(t *testing.T) {
	m := actionModel(t)
	installMenuConfig(t, &m, `
setmenu(menu_root, {
  {"f", actions.forward, "only forward"},
})
return {profiles = {}}
`)
	m, _ = pressModel(t, m, "space")
	if content := m.renderWhichKey(); strings.Contains(content, "reply") || !strings.Contains(content, "only forward") {
		t.Fatalf("replacement menu content = %q", content)
	}
	m, _ = pressModel(t, m, "r")
	if m.menu != "" {
		t.Fatal("replaced reply binding remains active")
	}

	draft, _ := draftActionModel(t)
	draft.config.Menus, draft.menus = m.config.Menus, m.config.Menus
	draft, _ = pressModel(t, draft, "space")
	if !strings.Contains(draft.renderWhichKey(), "discard message") {
		t.Fatal("root replacement changed the draft menu")
	}
}

func TestCommentedDefaultMenuSpecMatchesBuiltins(t *testing.T) {
	var source strings.Builder
	inMenu := false
	for _, line := range strings.Split(initTemplate, "\n") {
		if strings.HasPrefix(line, "-- setmenu(") {
			inMenu = true
		}
		if inMenu {
			source.WriteString(strings.TrimPrefix(line, "-- "))
			source.WriteByte('\n')
			if line == "-- })" {
				inMenu = false
			}
		}
	}
	source.WriteString("return {profiles = {}}\n")
	vm := lorekit.NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(source.String()); err != nil {
		t.Fatal(err)
	}
	menus, err := buildMenus(vm.MenuDefinitions(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range defaultMenus() {
		assertMenuNodesEqual(t, name, menus[name], want)
	}
}

func assertMenuNodesEqual(t *testing.T, path string, got, want *menuNode) {
	t.Helper()
	if got == nil || want == nil {
		t.Fatalf("%s: got=%v want=%v", path, got, want)
	}
	if got.key != want.key || got.description != want.description || got.action != want.action || got.custom != want.custom || len(got.children) != len(want.children) {
		t.Fatalf("%s: got=%#v want=%#v", path, got, want)
	}
	for i := range want.children {
		assertMenuNodesEqual(t, path+want.children[i].key, got.children[i], want.children[i])
	}
}

func TestMenuOverlayRejectsDefaultPrefixConflicts(t *testing.T) {
	for _, source := range []string{
		`defkey(menu_root,"qq",function() end); return {profiles={}}`,
		`defkey(menu_root,"r",function() end); return {profiles={}}`,
	} {
		vm := lorekit.NewLuaRuntime(nil)
		if err := vm.Load(source); err != nil {
			t.Fatal(err)
		}
		if _, err := buildMenus(vm.MenuDefinitions(), nil); err == nil {
			vm.Close()
			t.Fatalf("expected default-prefix conflict for %s", source)
		}
		vm.Close()
	}
}
