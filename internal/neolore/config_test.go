package neolore

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInitAndLoadConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "test-editor --wait")
	if _, err := LoadConfig(); err == nil || !strings.Contains(err.Error(), "neolore init") {
		t.Fatalf("missing config error: %v", err)
	}
	path, created, err := InitConfig()
	if err != nil || !created {
		t.Fatalf("path=%q created=%v err=%v", path, created, err)
	}
	dir, _ := ConfigDir()
	if path != filepath.Join(dir, "init.lua") {
		t.Fatal(path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sender", "name", "email", "smtp", "gopass", `"show", "-o"`, "editor", "nvim", "+", "leader", "setmenu", "menu_root", "menu_drafts", "defkey", "defgroup", "actions.reply_all", "b4", "xdg-open", "theme", "popup_action_key", "tags", "message_view", "In-Reply-To", "lorefetch", "lei", "send_smtp", "msmtp", "---(OR)", "on_fetch", "on_send", "---@type lorekit.Config"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("template missing %q", want)
		}
	}
	second, created, err := InitConfig()
	if err != nil || created || second != path {
		t.Fatalf("second=%q created=%v err=%v", second, created, err)
	}
	config, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	config.Close()
	if len(config.Profiles) != 0 || len(config.Editor) != 2 || config.Editor[0] != "test-editor" {
		t.Fatalf("profiles=%v editor=%v", config.Profiles, config.Editor)
	}
	wantTags := []TagDef{
		{Glyph: '!', Color: "#E06C60", Label: "important"},
		{Glyph: 'T', Color: "#7FA6D8", Label: "todo"},
		{Glyph: '?', Color: "#A6C88F"},
	}
	if !reflect.DeepEqual(config.Tags, wantTags) {
		t.Fatalf("tags = %#v", config.Tags)
	}

	custom := `defkey(menu_root, "b", function(ctx) end, "b4")
return {
  editor = {"nvim", "--noplugin"},
  leader = "comma",
  theme = { action_key = { fg = "#123456", bold = false }, popup_action_key = { underline = true } },
  message_view = { headers = { "Subject", "From" } },
  profiles = { test = { maildir = "/tmp/mail", views = {{label="week",query="date:1w.."}} } },
}`
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err = LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	defer config.Close()
	profile := config.Profiles["test"]
	if profile.Maildir != "/tmp/mail" || len(profile.Views) != 1 || profile.Views[0].Label != "week" || len(config.Editor) != 2 || config.Editor[1] != "--noplugin" || config.Theme.groups["action_key"].Foreground != "#123456" || *config.Theme.groups["action_key"].Bold || !*config.Theme.groups["popup_action_key"].Underline || len(config.MessageHeaders) != 2 || config.MessageHeaders[0] != "Subject" || config.MessageHeaders[1] != "From" || config.Leader != "comma" || config.Menus["root"].child("b") == nil || config.Menus["root"].child("b").description != "b4" {
		t.Fatalf("profile=%#v editor=%v", profile, config.Editor)
	}
}

func TestInitDoesNotOverwrite(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, _, err := InitConfig()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("-- custom\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, created, err := InitConfig(); err != nil || created {
		t.Fatalf("created=%v err=%v", created, err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "-- custom\n" {
		t.Fatal("existing config overwritten")
	}
}

func TestLoadConfigProfileOrder(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, _, err := InitConfig()
	if err != nil {
		t.Fatal(err)
	}
	custom := `return {profiles={
		["qemu-devel"] = {maildir="/tmp/qemu"},
		test = {maildir="/tmp/test"},
		["kernel-mm"] = {maildir="/tmp/mm"},
	}}`
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	defer config.Close()
	want := []string{"qemu-devel", "test", "kernel-mm"}
	if !reflect.DeepEqual(config.ProfileOrder, want) {
		t.Fatalf("ProfileOrder=%v want %v", config.ProfileOrder, want)
	}
}

func TestLoadConfigLeavesSMTPPasswordThunkLazy(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, _, err := InitConfig()
	if err != nil {
		t.Fatal(err)
	}
	custom := `return {
	sender = {name="Test", email="test@example.com"},
	smtp = {
		host = "smtp.example.com", port = 587, username = "test",
		password = function() error("password thunk must not run at load") end,
	},
	profiles = { p = {maildir="/tmp/p"} },
}`
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	defer config.Close()
	smtp := config.Profiles["p"].SMTP
	if smtp == nil || smtp.Host != "smtp.example.com" || smtp.Port != 587 || smtp.Username != "test" || smtp.Password != "" {
		t.Fatalf("smtp=%#v", smtp)
	}
}
func TestLoadConfigInstallsLuaDefinitions(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, _, err := InitConfig(); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	defer config.Close()
	if config.LuaDefsWarning != nil {
		t.Fatalf("warning: %v", config.LuaDefsWarning)
	}
	dir, _ := ConfigDir()
	for _, name := range []string{"arr.d.lua", "runtime.d.lua", "neolore.d.lua"} {
		if _, err := os.Stat(filepath.Join(dir, ".lua-defs", name)); err != nil {
			t.Errorf("missing LuaLS definition %s: %v", name, err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, ".luarc.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), ".lua-defs") {
		t.Fatalf(".luarc.json = %q", data)
	}
}

func TestLoadConfigWarnsAboutUnmanagedLuaRC(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, _, err := InitConfig(); err != nil {
		t.Fatal(err)
	}
	dir, _ := ConfigDir()
	user := "{\n  \"workspace.library\": []\n}\n"
	if err := os.WriteFile(filepath.Join(dir, ".luarc.json"), []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}
	config, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	defer config.Close()
	if config.LuaDefsWarning == nil || !strings.Contains(config.LuaDefsWarning.Error(), ".lua-defs") {
		t.Fatalf("warning = %v", config.LuaDefsWarning)
	}
	data, _ := os.ReadFile(filepath.Join(dir, ".luarc.json"))
	if string(data) != user {
		t.Fatalf("user .luarc.json overwritten: %q", data)
	}
}
