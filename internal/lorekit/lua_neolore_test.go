package lorekit

import (
	"reflect"
	"strings"
	"testing"
)

func TestLuaMenuDefinitionsAndActions(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	err := vm.Load(`
defgroup(menu_root, "b", "b4")
defkey(menu_root, "bb", function(ctx)
  assert(ctx.profile == "kernel")
  assert(ctx.maildir == "/tmp/mail")
  assert(ctx.kind == "mail")
  assert(ctx.path == "/tmp/mail/cur/message")
  assert(ctx.filename == "cur/message")
  assert(ctx.id == "patch@example")
  assert(ctx.mail.message_id == "<patch@example>")
  assert(ctx.mail.subject == "patch")
  assert(ctx.mail.headers["X-Test"] == "yes")
  assert(ctx.raw == "raw message")
  return "downloaded " .. ctx.id
end, "download patch")
defkey(menu_root, "b<spc>c", function(ctx) return "nested" end)
defkey(menu_root, "x", function(ctx) return {ok=false, stderr="command failed\n"} end)
defkey(menu_drafts, "c", function(ctx)
  assert(ctx.kind == "draft")
  return {ok=true, status="draft checked"}
end, "check draft")
return {profiles = {}}
`)
	if err != nil {
		t.Fatal(err)
	}
	definitions := vm.MenuDefinitions()
	root := definitions["root"]
	if root.Replace || len(root.Bindings) != 4 {
		t.Fatalf("root = %#v", root)
	}
	if !root.Bindings[0].Group || root.Bindings[0].Description != "b4" ||
		!reflect.DeepEqual(root.Bindings[2].Sequence, []string{"b", "space", "c"}) || root.Bindings[2].Description != "action" {
		t.Fatalf("root bindings = %#v", root.Bindings)
	}
	selection := MessageActionContext{
		Profile: "kernel", Maildir: "/tmp/mail", Kind: "mail", Path: "/tmp/mail/cur/message", Filename: "cur/message",
		Mail: Mail{MessageID: "<patch@example>", Subject: "patch", Headers: map[string]string{"X-Test": "yes"}}, Raw: []byte("raw message"),
	}
	result, err := vm.RunMenuAction("root", []string{"b", "b"}, selection)
	if err != nil || result.Status != "downloaded patch@example" {
		t.Fatalf("result=%#v err=%v", result, err)
	}
	result, err = vm.RunMenuAction("root", []string{"b", "space", "c"}, selection)
	if err != nil || result.Status != "nested" {
		t.Fatalf("nested result=%#v err=%v", result, err)
	}
	if _, err := vm.RunMenuAction("root", []string{"x"}, selection); err == nil || !strings.Contains(err.Error(), "command failed") {
		t.Fatalf("failed result error = %v", err)
	}
	selection.Kind = "draft"
	result, err = vm.RunMenuAction("draft", []string{"c"}, selection)
	if err != nil || result.Status != "draft checked" {
		t.Fatalf("result=%#v err=%v", result, err)
	}
}

func TestSetMenuReplacesTreeAndSupportsBuiltins(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`
defkey(menu_root, "old", function() end)
setmenu(menu_root, {
  {"r", group = "reply"},
  {"ra", actions.reply_all, "reply all"},
  {"b", function(ctx) return "replacement" end, "custom"},
})
return {profiles = {}}
`); err != nil {
		t.Fatal(err)
	}
	definition := vm.MenuDefinitions()["root"]
	if !definition.Replace || len(definition.Bindings) != 3 {
		t.Fatalf("definition = %#v", definition)
	}
	if definition.Bindings[1].Action != "reply-all" || definition.Bindings[1].Group {
		t.Fatalf("built-in binding = %#v", definition.Bindings[1])
	}
	result, err := vm.RunMenuAction("root", []string{"b"}, MessageActionContext{})
	if err != nil || result.Status != "replacement" {
		t.Fatalf("result=%#v err=%v", result, err)
	}
	if _, err := vm.RunMenuAction("root", []string{"o", "l", "d"}, MessageActionContext{}); err == nil {
		t.Fatal("setmenu retained a binding defined before replacement")
	}
}

func TestWrappedBuiltinActionHandler(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`
defkey(menu_root, "x", function(ctx)
  return actions.forward(ctx)
end)
return {profiles = {}}
`); err != nil {
		t.Fatal(err)
	}
	result, err := vm.RunMenuAction("root", []string{"x"}, MessageActionContext{})
	if err != nil || result.Action != "forward" {
		t.Fatalf("result=%#v err=%v", result, err)
	}
}

func TestLuaMenuValidation(t *testing.T) {
	tests := []struct {
		name   string
		config string
		want   string
	}{
		{name: "action then child", config: `defkey(menu_root,"b",function() end); defkey(menu_root,"bc",function() end)`, want: `prefix "b" is already an action`},
		{name: "child then action", config: `defkey(menu_root,"bc",function() end); defkey(menu_root,"b",function() end)`, want: `prefix of another binding`},
		{name: "group then action", config: `defgroup(menu_root,"b","group"); defkey(menu_root,"bc",function() end); defkey(menu_root,"b",function() end)`, want: `prefix of another binding`},
		{name: "action then group", config: `defkey(menu_root,"b",function() end); defgroup(menu_root,"b","group")`, want: `already an action`},
		{name: "unknown menu", config: `defkey("other","b",function() end)`, want: "unknown menu"},
		{name: "unknown special key", config: `defkey(menu_root,"<wat>",function() end)`, want: "unknown key"},
		{name: "bad handler", config: `defkey(menu_root,"b","unknown-action")`, want: "actions.<name>"},
		{name: "group handler", config: `setmenu(menu_root,{{"b",function() end,group="bad"}})`, want: "cannot also have a handler"},
		{name: "description type", config: `defkey(menu_root,"b",function() end,42)`, want: "description must be a string"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			vm := NewLuaRuntime(nil)
			defer vm.Close()
			if err := vm.Load(test.config); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}

func TestLuaTagDefinitions(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`return { tags = {
		{ "T", "#7FA6D8", "todo" },
		{ "!", "#E06C60" },
	} }`); err != nil {
		t.Fatal(err)
	}
	defs, err := vm.TagDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	want := []TagDefinition{{Glyph: 'T', Color: "#7FA6D8", Label: "todo"}, {Glyph: '!', Color: "#E06C60"}}
	if !reflect.DeepEqual(defs, want) {
		t.Fatalf("definitions = %#v, want %#v", defs, want)
	}
}

func TestLuaTagDefinitionsDefaultsAndValidation(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`return { profiles = {} }`); err != nil {
		t.Fatal(err)
	}
	defs, err := vm.TagDefinitions()
	if err != nil || len(defs) != 0 {
		t.Fatalf("definitions = %#v err=%v", defs, err)
	}

	tests := []struct {
		name   string
		config string
		want   string
	}{
		{name: "map form", config: `return { tags = { ["!"] = "#fff" } }`, want: "array of { glyph, color [, label] }"},
		{name: "multi character glyph", config: `return { tags = { { "!!", "#fff" } } }`, want: "single character"},
		{name: "longer glyph", config: `return { tags = { { "tag", "#fff" } } }`, want: "single character"},
		{name: "duplicate glyph", config: `return { tags = { { "!", "#fff" }, { "T", "#fff" }, { "!", "#000" } } }`, want: `tags[3] glyph "!" duplicates tags[1]`},
		{name: "non string color", config: `return { tags = { { "!", 42 } } }`, want: "color must be a non-empty string"},
		{name: "empty color", config: `return { tags = { { "!", " " } } }`, want: "color must be a non-empty string"},
		{name: "empty label", config: `return { tags = { { "!", "#fff", "" } } }`, want: "label must be a non-empty string"},
		{name: "non string label", config: `return { tags = { { "!", "#fff", 7 } } }`, want: "label must be a non-empty string"},
		{name: "entry not a table", config: `return { tags = { "!" } }`, want: "must be a table"},
		{name: "missing color", config: `return { tags = { { "!" } } }`, want: "{ glyph, color }"},
		{name: "too many fields", config: `return { tags = { { "!", "#fff", "todo", "extra" } } }`, want: "{ glyph, color, label }"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			vm := NewLuaRuntime(nil)
			defer vm.Close()
			if err := vm.Load(test.config); err != nil {
				t.Fatal(err)
			}
			if _, err := vm.TagDefinitions(); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
}
