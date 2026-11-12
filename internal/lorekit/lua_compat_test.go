package lorekit

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func luaForHook(t *testing.T, body string) *LuaRuntime {
	t.Helper()
	vm := NewLuaRuntime(nil)
	t.Cleanup(vm.Close)
	err := vm.Load(`config = { profiles = { test = { maildir = "/tmp/test", on_fetch = function(label, maildir)
` + body + `
end } } }`)
	if err != nil {
		t.Fatal(err)
	}
	return vm
}

func assertLuaHook(t *testing.T, body string) {
	t.Helper()
	vm := luaForHook(t, body)
	ok, err := vm.CallOnFetch("test", "/tmp/test")
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestLuaConfigResolutionParity(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`return {
  sender = { name = "Global User", email = "global@example.com" },
  profiles = {
    ["local"] = { name = "Local User", email = "local@example.com", maildir = "/tmp/local", views = {{label="patches",query="subject:[PATCH]"}}, smtp = {host="smtp.example.com",username="me@example.com",password="literal secret",starttls=true} },
    inherited = { maildir = "/tmp/inherited", views = {{label="inbox",query="date:1w.."}} },
    partial = { name = "Local Name", maildir = "/tmp/partial" },
  },
}`); err != nil {
		t.Fatal(err)
	}
	local, err := vm.ResolveProfile("local")
	if err != nil || local.Label != "local" || local.Name != "Local User" || local.Email != "local@example.com" || local.Maildir != "/tmp/local" || len(local.Views) != 1 {
		t.Fatalf("%#v %v", local, err)
	}
	if local.SMTP == nil || local.SMTP.Host != "smtp.example.com" || local.SMTP.Username != "me@example.com" || local.SMTP.Password != "literal secret" || local.SMTP.StartTLS == nil || !*local.SMTP.StartTLS {
		t.Fatalf("smtp=%#v", local.SMTP)
	}
	inherited, err := vm.ResolveProfile("inherited")
	if err != nil || inherited.Name != "Global User" || inherited.Email != "global@example.com" || inherited.SMTP != nil {
		t.Fatalf("%#v %v", inherited, err)
	}
	partial, err := vm.ResolveProfile("partial")
	if err != nil || partial.Name != "Local Name" || partial.Email != "global@example.com" {
		t.Fatalf("%#v %v", partial, err)
	}
	all, err := vm.ResolveAllProfiles()
	if err != nil || len(all) != 3 || all["inherited"].Name != "Global User" {
		t.Fatalf("%#v %v", all, err)
	}
	if order := vm.ProfileOrder(); !reflect.DeepEqual(order, []string{"local", "inherited", "partial"}) {
		t.Fatalf("profile order=%v", order)
	}

	defaults := NewLuaRuntime(nil)
	defer defaults.Close()
	if err := defaults.Load(`return {profiles={p={maildir="/tmp/p"}}}`); err != nil {
		t.Fatal(err)
	}
	p, err := defaults.ResolveProfile("p")
	if err != nil || p.Name != "Anonymous" || p.Email != "unknown@localhost" {
		t.Fatalf("%#v %v", p, err)
	}
	if defaults.MarginColumn() != 100 {
		t.Fatal("default margin")
	}
	if err := defaults.Load(`return {margin_column=80,profiles={p={maildir="/tmp/p"}}}`); err != nil || defaults.MarginColumn() != 80 {
		t.Fatalf("margin=%d %v", defaults.MarginColumn(), err)
	}
}

func TestLuaSHParity(t *testing.T) {
	t.Run("works_and_no_opts", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({"sh","-c","printf hello"}); return r.ok and r.exit_code==0 and r.stdout=="hello"`)
	})
	t.Run("captures_error", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({"sh","-c","printf err >&2; exit 7"}); return not r.ok and r.exit_code==7 and r.stderr=="err"`)
	})
	t.Run("missing_command", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({"lorebird-command-that-does-not-exist"}); return not r.ok and r.exit_code==-1 and r.stderr~=""`)
	})
	t.Run("stdin_string", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({"cat"},{stdin="hello"}); return r.ok and r.stdout=="hello"`)
	})
	t.Run("stdin_multiline", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({"cat"},{stdin="one\ntwo\n"}); return r.ok and r.stdout=="one\ntwo\n"`)
	})
	t.Run("stdin_file_and_override", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "input")
		if err := os.WriteFile(path, []byte("file"), 0o644); err != nil {
			t.Fatal(err)
		}
		assertLuaHook(t, `local a=sh({"cat"},{stdin_file="`+path+`"}); local b=sh({"cat"},{stdin_file="`+path+`",stdin="override"}); return a.ok and a.stdout=="file" and b.ok and b.stdout=="override"`)
	})
	t.Run("stdin_file_not_found", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({"cat"},{stdin_file="/definitely/missing/lorebird"}); return not r.ok and r.exit_code==-1 and r.stderr:find("cannot open stdin_file",1,true)~=nil`)
	})
	t.Run("empty_command", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({}); return not r.ok and r.exit_code==-1 and r.stderr=="sh: empty command"`)
	})
	t.Run("env", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({"sh","-c","printf \"$LOREBIRD_TEST\""},{env={LOREBIRD_TEST="yes"}}); return r.ok and r.stdout=="yes"`)
	})
	t.Run("cwd", func(t *testing.T) {
		dir := t.TempDir()
		assertLuaHook(t, `local r=sh({"sh","-c","printf \"$PWD\""},{cwd=`+strconv.Quote(dir)+`}); return r.ok and r.stdout==`+strconv.Quote(dir))
	})
	t.Run("gpg_pattern", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({"sh","-c","cat; printf signature"},{stdin="message\n"}); return r.ok and r.stdout=="message\nsignature"`)
	})
	t.Run("interactive_terminal", func(t *testing.T) {
		vm := luaForHook(t, `local r=sh({"sh","-c","IFS= read -r secret; printf 'unlock prompt\\n' >&2; printf '%s' \"$secret\""},{interactive=true}); return r.ok and r.stdout=="terminal secret" and r.stderr=="unlock prompt\n"`)
		var terminalStderr bytes.Buffer
		vm.interactive = func(command *exec.Cmd) ExecResult {
			var stdout, stderr bytes.Buffer
			command.Stdin = strings.NewReader("terminal secret\n")
			command.Stdout = &stdout
			command.Stderr = io.MultiWriter(&stderr, &terminalStderr)
			if err := command.Run(); err != nil {
				return ExecResult{ExitCode: -1, Stderr: err.Error()}
			}
			return ExecResult{Stdout: stdout.String(), Stderr: stderr.String()}
		}
		ok, err := vm.CallOnFetch("test", "/tmp/test")
		if err != nil || !ok {
			t.Fatalf("interactive sh: ok=%v err=%v", ok, err)
		}
		if terminalStderr.String() != "unlock prompt\n" {
			t.Fatalf("terminal stderr = %q", terminalStderr.String())
		}
	})
	t.Run("interactive_without_terminal", func(t *testing.T) {
		assertLuaHook(t, `local r=sh({"sh","-c","exit 99"},{interactive=true}); return not r.ok and r.exit_code==-1 and r.stderr:find("interactive frontend",1,true)~=nil`)
	})
}

func TestLuaHelpersAndHooksParity(t *testing.T) {
	t.Run("read_write_and_mail", func(t *testing.T) {
		assertLuaHook(t, `local p=write_tmpfile("contents"); local m={from="A <a@b>",to="C <c@d>",subject="s",body_text="body",headers={}}; local raw=mail_to_rfc2822(m); return read_file(p)=="contents" and raw:find("Subject: s",1,true)~=nil`)
	})
	t.Run("status", func(t *testing.T) {
		vm := NewLuaRuntime(nil)
		defer vm.Close()
		var got []Progress
		vm.SetProgressSink(func(p Progress) { got = append(got, p) })
		if err := vm.Load(`return {profiles={p={maildir="/tmp",on_fetch=function() status(5,nil,"custom"); status(7); return true end}}}`); err != nil {
			t.Fatal(err)
		}
		if ok, err := vm.CallOnFetch("p", "/tmp"); err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
		if len(got) != 2 || got[0].Done != 5 || got[0].Total != nil || got[0].Note != "custom" || got[1].Done != 7 || got[1].Total != nil || got[1].Note != "" {
			t.Fatalf("%#v", got)
		}
	})
	t.Run("status_without_sink_is_noop", func(t *testing.T) {
		assertLuaHook(t, `status(3,10,"halfway"); return true`)
	})
	t.Run("falsy_fetch", func(t *testing.T) {
		vm := luaForHook(t, `return false`)
		if ok, err := vm.CallOnFetch("test", "/tmp/test"); err != nil || ok {
			t.Fatalf("%v %v", ok, err)
		}
	})
	t.Run("reply_return_and_in_place", func(t *testing.T) {
		vm := NewLuaRuntime(nil)
		defer vm.Close()
		if err := vm.Load(`return {profiles={p={maildir="/tmp"}},on_reply=function(profile,parent,mail) mail.cc="added@example.com"; mail.subject="changed" end}`); err != nil {
			t.Fatal(err)
		}
		reply, err := vm.CallOnReply("p", Mail{Subject: "parent"}, Mail{Headers: map[string]string{}})
		if err != nil || reply.Cc != "added@example.com" || reply.Subject != "changed" {
			t.Fatalf("%#v %v", reply, err)
		}
	})
	t.Run("send_true_false", func(t *testing.T) {
		for _, test := range []struct {
			ret  string
			want bool
		}{{"true", true}, {"false", false}} {
			vm := NewLuaRuntime(nil)
			if err := vm.Load(`return {profiles={p={maildir="/tmp"}},on_send=function(profile,mail) return ` + test.ret + ` end}`); err != nil {
				t.Fatal(err)
			}
			_, ok, err := vm.DeliverOnSend("p", Mail{Headers: map[string]string{}})
			vm.Close()
			if err != nil || ok != test.want {
				t.Fatalf("return=%s ok=%v err=%v", test.ret, ok, err)
			}
		}
	})
	t.Run("send_smtp_no_config", func(t *testing.T) {
		assertLuaHook(t, `local r=send_smtp("From: a@b\nTo: c@d\n\nbody\n"); return not r.ok and r.error:find("no smtp config",1,true)~=nil`)
	})
}

func TestLuaSMTPPasswordThunkFailure(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`return {profiles={p={maildir="/tmp",smtp={host="localhost",password=function() error("secret unavailable") end}}}}`); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.ResolveAllProfiles(); err != nil {
		t.Fatalf("password thunk evaluated during config load: %v", err)
	}
	_, ok, err := vm.DeliverOnSend("p", Mail{From: "a@b", To: "c@d", Headers: map[string]string{}})
	if err == nil || ok || !strings.Contains(err.Error(), "secret unavailable") {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestLuaConfigFileScalarsAndHookPresence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.lua")
	config := `return {
  theme = "dark",
  ui_scale = 2,
  margin_column = 80,
  sender = { name = "User", email = "user@example.com" },
  profiles = {
    p = {
      maildir = "/tmp/p",
      on_fetch = function() return true end,
      views = {{label="all",query="date:0d.."}},
    },
  },
  on_reply = function() end,
  on_send = function() end,
}`
	if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.LoadFile(path); err != nil {
		t.Fatal(err)
	}
	if vm.Theme() != "dark" || vm.UIScale() != 2 || vm.MarginColumn() != 80 {
		t.Fatalf("theme=%q scale=%v margin=%d", vm.Theme(), vm.UIScale(), vm.MarginColumn())
	}
	if !vm.HasOnReply() || !vm.HasOnSend() || !vm.HasOnFetch("p") {
		t.Fatal("hook presence not detected")
	}
	profile, err := vm.ResolveProfile("p")
	if err != nil || profile.Name != "User" || profile.Email != "user@example.com" || len(profile.Views) != 1 {
		t.Fatalf("%#v %v", profile, err)
	}
}

func TestLuaSendSMTPEnvelopeParity(t *testing.T) {
	raw := "From: A <a@b>\nTo: c@d\nCc: c2@d\nBcc: hidden@example.com\nSubject: s\nDate: Mon, 01 Jan 2024 10:00:00 +0000\n\nbody\n"
	message, err := MailFromRaw([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if message.Bcc != "hidden@example.com" || message.Date == "" {
		t.Fatalf("raw message lost fields: %#v", message)
	}
	_, recipients, err := Envelope(message)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, recipient := range recipients {
		if recipient == "hidden@example.com" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Bcc recipient missing from envelope: %v", recipients)
	}

	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`return {profiles={p={maildir="/tmp",smtp={host="localhost",username="u"}}},on_send=function(profile,mail)
		local r = send_smtp("From: a@b\nSubject: x\n\nbody\n")
		assert(not r.ok and r.error:find("no recipients found in message",1,true))
		return true
	end}`); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := vm.DeliverOnSend("p", Mail{Headers: map[string]string{}}); err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestFetchPhaseNoteParity(t *testing.T) {
	for phase, want := range map[string]string{
		"bytes":     "downloading",
		"messages":  "saving",
		"challenge": "solving anti-bot challenge",
		"other":     "other",
	} {
		if got := fetchPhaseNote(phase); got != want {
			t.Fatalf("%q: got %q want %q", phase, got, want)
		}
	}
}

func TestHookFallbackPrecedence(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`
config = {
  on_fetch = function(label, maildir) return false end,
  on_reply = function(profile, parent, mail) mail.subject = "global" end,
  on_send = function(profile, mail) mail.headers["X-Send"] = "global"; return true end,
  profiles = {
    inherits = { maildir = "/tmp/inherits" },
    overrides = {
      maildir = "/tmp/overrides",
      on_fetch = function(label, maildir) return true end,
      on_reply = function(profile, parent, mail) mail.subject = "profile" end,
      on_send = function(profile, mail) mail.headers["X-Send"] = "profile"; return true end,
    },
  },
}`); err != nil {
		t.Fatal(err)
	}

	if ok, err := vm.CallOnFetch("inherits", "/tmp/inherits"); err != nil || ok {
		t.Fatalf("global on_fetch fallback: ok=%v err=%v", ok, err)
	}
	if ok, err := vm.CallOnFetch("overrides", "/tmp/overrides"); err != nil || !ok {
		t.Fatalf("profile on_fetch override: ok=%v err=%v", ok, err)
	}
	if !vm.HasOnFetch("inherits") || !vm.HasOnFetch("overrides") {
		t.Fatal("effective on_fetch not detected")
	}

	parent := Mail{Subject: "parent", Headers: map[string]string{}}
	reply, err := vm.CallOnReply("inherits", parent, Mail{Headers: map[string]string{}})
	if err != nil || reply.Subject != "global" {
		t.Fatalf("global on_reply fallback: %#v %v", reply, err)
	}
	reply, err = vm.CallOnReply("overrides", parent, Mail{Headers: map[string]string{}})
	if err != nil || reply.Subject != "profile" {
		t.Fatalf("profile on_reply override: %#v %v", reply, err)
	}
	if !vm.HasOnReplyFor("inherits") || !vm.HasOnReplyFor("overrides") {
		t.Fatal("effective on_reply not detected")
	}

	sent, ok, err := vm.DeliverOnSend("inherits", Mail{Headers: map[string]string{}})
	if err != nil || !ok || sent.Headers["X-Send"] != "global" {
		t.Fatalf("global on_send fallback: ok=%v %#v err=%v", ok, sent, err)
	}
	sent, ok, err = vm.DeliverOnSend("overrides", Mail{Headers: map[string]string{}})
	if err != nil || !ok || sent.Headers["X-Send"] != "profile" {
		t.Fatalf("profile on_send override: ok=%v %#v err=%v", ok, sent, err)
	}
	if !vm.HasOnSendFor("inherits") || !vm.HasOnSendFor("overrides") {
		t.Fatal("effective on_send not detected")
	}
}

func TestHookBuiltinDefaults(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`return {profiles={p={maildir="/tmp"}}}`); err != nil {
		t.Fatal(err)
	}
	if ok, err := vm.CallOnFetch("p", "/tmp"); err != nil || !ok {
		t.Fatalf("default on_fetch should allow indexing: ok=%v err=%v", ok, err)
	}
	reply := Mail{Subject: "prefilled", Headers: map[string]string{}}
	got, err := vm.CallOnReply("p", Mail{Subject: "parent", Headers: map[string]string{}}, reply)
	if err != nil || got.Subject != "prefilled" {
		t.Fatalf("default on_reply should keep prefill: %#v %v", got, err)
	}
	if _, ok, err := vm.DeliverOnSend("p", Mail{Headers: map[string]string{}}); ok || err == nil || !strings.Contains(err.Error(), "no on_send") {
		t.Fatalf("default on_send without smtp should error: ok=%v err=%v", ok, err)
	}
	if vm.HasOnFetch("p") || vm.HasOnReplyFor("p") || vm.HasOnSendFor("p") {
		t.Fatal("built-in defaults should not report a Lua hook")
	}
}

func TestProfileOnlyHooks(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	if err := vm.Load(`return {profiles={p={maildir="/tmp",
		on_fetch=function() return true end,
		on_reply=function(profile,parent,mail) mail.subject="profile" end,
		on_send=function(profile,mail) mail.headers["X-Send"]="profile"; return true end,
	}}}`); err != nil {
		t.Fatal(err)
	}
	if ok, err := vm.CallOnFetch("p", "/tmp"); err != nil || !ok {
		t.Fatalf("on_fetch: ok=%v err=%v", ok, err)
	}
	reply, err := vm.CallOnReply("p", Mail{Subject: "parent", Headers: map[string]string{}}, Mail{Headers: map[string]string{}})
	if err != nil || reply.Subject != "profile" {
		t.Fatalf("on_reply: %#v %v", reply, err)
	}
	sent, ok, err := vm.DeliverOnSend("p", Mail{Headers: map[string]string{}})
	if err != nil || !ok || sent.Headers["X-Send"] != "profile" {
		t.Fatalf("on_send: ok=%v %#v err=%v", ok, sent, err)
	}
}

func TestLuaStatusAndEventSink(t *testing.T) {
	vm := NewLuaRuntime(nil)
	defer vm.Close()
	var events []Event
	vm.SetEventSink(func(event Event) { events = append(events, event) })
	if err := vm.Load(`return {profiles={p={maildir="/tmp",on_fetch=function()
		status("hello from lua")
		event("custom", { count = 2, items = {"a", "b"}, ok = true })
		return true
	end}}}`); err != nil {
		t.Fatal(err)
	}
	if ok, err := vm.CallOnFetch("p", "/tmp"); err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if len(events) != 2 {
		t.Fatalf("events=%#v", events)
	}
	if events[0].Method != "status" {
		t.Fatalf("status event: %#v", events[0])
	}
	statusData, ok := events[0].Data.(map[string]any)
	if !ok || statusData["text"] != "hello from lua" {
		t.Fatalf("status data: %#v", events[0].Data)
	}
	customData, ok := events[1].Data.(map[string]any)
	if !ok || customData["count"] != int64(2) || customData["ok"] != true {
		t.Fatalf("custom data: %#v", events[1].Data)
	}
	items, ok := customData["items"].([]any)
	if !ok || len(items) != 2 || items[0] != "a" || items[1] != "b" {
		t.Fatalf("custom items: %#v", customData["items"])
	}
}
