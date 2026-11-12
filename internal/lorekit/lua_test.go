package lorekit

import (
	"io"
	"reflect"
	"strings"
	"testing"

	rt "github.com/arnodel/golua/runtime"
)

func TestLuaConfigHooksAndBuiltins(t *testing.T) {
	vm := NewLuaRuntime(io.Discard)
	defer vm.Close()
	err := vm.Load(`
return {
  profiles = { test = {
    maildir = "/tmp/unused",
    on_fetch = function(label, maildir)
      local r = sh({"sh", "-c", "printf ok"}, {env = {SPIKE_TEST = "yes"}})
      return label == "test" and maildir == "/tmp/unused" and r.ok and r.stdout == "ok"
    end,
  }},
  on_reply = function(profile, parent, mail)
    mail.subject = "hooked: " .. parent.subject
    mail.headers["X-Test"] = "yes"
  end,
  on_send = function(profile, mail)
    mail.headers["X-Send"] = "yes"
    local raw = mail_to_rfc2822(mail)
    local path = write_tmpfile(raw)
    assert(read_file(path) == raw)
  end,
}
`)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := vm.CallOnFetch("test", "/tmp/unused")
	if err != nil || !ok {
		t.Fatalf("fetch: %v %v", ok, err)
	}
	parent := Mail{Subject: "parent", Headers: map[string]string{}}
	reply, err := vm.CallOnReply("test", parent, Mail{Headers: map[string]string{}})
	if err != nil || reply.Subject != "hooked: parent" || reply.Headers["X-Test"] != "yes" {
		t.Fatalf("reply %#v %v", reply, err)
	}
	sent, err := vm.CallOnSend("test", Mail{From: "A <a@b>", To: "C <c@d>", Subject: "s", BodyText: "body", Headers: map[string]string{}})
	if err != nil || sent.Headers["X-Send"] != "yes" {
		t.Fatalf("send %#v %v", sent, err)
	}
}

func TestLuaGlobalConfigStyle(t *testing.T) {
	vm := NewLuaRuntime(io.Discard)
	defer vm.Close()
	if err := vm.Load(`config = { profiles = { p = { maildir = "/tmp" } } }`); err != nil {
		t.Fatal(err)
	}
	ok, err := vm.CallOnFetch("p", "/tmp")
	if err != nil || !ok {
		t.Fatalf("%v %v", ok, err)
	}
	if _, err := vm.CallOnSend("p", Mail{}); err == nil || !strings.Contains(err.Error(), "no on_send") {
		t.Fatalf("missing dispatch error: %v", err)
	}
}

func TestLuaProfileOrder(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   []string
	}{
		{
			name: "returned_table",
			source: `return {profiles={
				["qemu-devel"] = {},
				test = {},
				["kernel-mm"] = {},
			}}`,
			want: []string{"qemu-devel", "test", "kernel-mm"},
		},
		{
			name:   "global_config",
			source: `config = {profiles={zeta={}, alpha={}, ["kernel-mm"]={}}}`,
			want:   []string{"zeta", "alpha", "kernel-mm"},
		},
		{
			name:   "named_profiles_table",
			source: "local p = {zebra={}, ant={}}\nreturn {profiles=p}",
			want:   []string{"zebra", "ant"},
		},
		{
			name:   "config_table_variable",
			source: "local cfg = {profiles={z={}, a={}}}\nreturn cfg",
			want:   []string{"z", "a"},
		},
		{
			name:   "dynamic_profiles_fall_back_to_sorted",
			source: "local p = {}\np.zeta = {}\np.alpha = {}\nreturn {profiles=p}",
			want:   []string{"alpha", "zeta"},
		},
		{
			name:   "empty_profiles",
			source: `return {profiles={}}`,
			want:   []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vm := NewLuaRuntime(io.Discard)
			defer vm.Close()
			if err := vm.Load(tt.source); err != nil {
				t.Fatal(err)
			}
			if got := vm.ProfileOrder(); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("ProfileOrder()=%v want %v", got, tt.want)
			}
		})
	}
}

func TestLuaSMTPGlobalDefaults(t *testing.T) {
	vm := NewLuaRuntime(io.Discard)
	defer vm.Close()
	if err := vm.Load(`
return {
  smtp = {
    host = "smtp.example.com", port = 2525,
    username = "global-user", password = "global-secret",
  },
  profiles = {
    inherited = { maildir = "/tmp/inherited" },
    override = {
      maildir = "/tmp/override",
      smtp = { host = "localhost", username = "local-user", password = "local-secret" },
    },
  },
}`); err != nil {
		t.Fatal(err)
	}
	profiles, err := vm.ResolveAllProfiles()
	if err != nil {
		t.Fatal(err)
	}
	inherited := profiles["inherited"].SMTP
	if inherited == nil || inherited.Host != "smtp.example.com" || inherited.Port != 2525 || inherited.Username != "global-user" || inherited.Password != "global-secret" || !inherited.UseSTARTTLS() {
		t.Fatalf("inherited smtp=%#v", inherited)
	}
	override := profiles["override"].SMTP
	if override == nil || override.Host != "localhost" || override.Port != 2525 || override.Username != "local-user" || override.Password != "local-secret" {
		t.Fatalf("override smtp=%#v", override)
	}
}

func TestLuaSMTPPasswordStringIsVerbatim(t *testing.T) {
	vm := NewLuaRuntime(io.Discard)
	defer vm.Close()
	if err := vm.Load(`return {profiles={p={maildir="/tmp",smtp={host="smtp",password="eval:false"}}}}`); err != nil {
		t.Fatal(err)
	}
	profiles, err := vm.ResolveAllProfiles()
	if err != nil {
		t.Fatal(err)
	}
	if smtp := profiles["p"].SMTP; smtp == nil || smtp.Password != "eval:false" {
		t.Fatalf("smtp=%#v", smtp)
	}
}

func TestLuaSMTPPasswordThunkErrors(t *testing.T) {
	for _, test := range []struct {
		name   string
		source string
		want   string
	}{
		{
			name:   "function must return string",
			source: `return {profiles={p={maildir="/tmp",smtp={host="smtp",password=function() return 42 end}}}}`,
			want:   "must return a string",
		},
		{
			name:   "function error propagates",
			source: `return {profiles={p={maildir="/tmp",smtp={host="smtp",password=function() error("secret unavailable") end}}}}`,
			want:   "secret unavailable",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			vm := NewLuaRuntime(io.Discard)
			defer vm.Close()
			if err := vm.Load(test.source); err != nil {
				t.Fatal(err)
			}
			if _, err := vm.ResolveAllProfiles(); err != nil {
				t.Fatalf("password thunk evaluated during config load: %v", err)
			}
			_, ok, err := vm.DeliverOnSend("p", Mail{From: "a@b", To: "c@d", Headers: map[string]string{}})
			if err == nil || ok || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("ok=%v error=%v want %q", ok, err, test.want)
			}
		})
	}
}

func TestLuaSMTPPasswordThunkCanShellOut(t *testing.T) {
	vm := NewLuaRuntime(io.Discard)
	defer vm.Close()
	// The thunk runs inside send_smtp(), i.e. while the hook already owns the
	// VM, so it also covers nested Go->Lua calls from a builtin.
	if err := vm.Load(`
return {
  profiles={p={maildir="/tmp",smtp={host="127.0.0.1",port=1,password=function()
    local result = sh({"sh", "-c", "printf 'secret\\n'"})
    return result.stdout
  end}}},
  on_send=function(profile, mail) send_smtp(mail_to_rfc2822(mail)); return true end,
}`); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.ResolveAllProfiles(); err != nil {
		t.Fatal(err)
	}
	_, ok, err := vm.DeliverOnSend("p", Mail{From: "a@b", To: "c@d", BodyText: "x", Headers: map[string]string{}})
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if vm.smtp.Password != "secret" {
		t.Fatalf("smtp=%#v", vm.smtp)
	}
}

// The Lua runtime has a single owner. A second goroutine entering it must fail
// loudly instead of racing on the Lua stack; sequential calls must be
// unaffected, and nested Go->Lua calls made from inside a hook (SMTP password
// thunks) must not trip the guard.
func TestLuaRuntimeRejectsConcurrentCalls(t *testing.T) {
	vm := NewLuaRuntime(io.Discard)
	defer vm.Close()

	started := make(chan struct{})
	release := make(chan struct{})
	vm.r.SetEnvGoFunc(vm.r.GlobalEnv(), "hold", func(t *rt.Thread, c *rt.GoCont) (rt.Cont, error) {
		close(started)
		<-release
		return c.Next(), nil
	}, 0, false)

	if err := vm.Load(`return {profiles={test={maildir="/tmp"}}, on_reply=function() hold() end}`); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := vm.CallOnReply("test", Mail{}, Mail{})
		done <- err
	}()
	<-started

	if _, err := vm.CallOnFetch("test", "/tmp"); err == nil || !strings.Contains(err.Error(), "single owner") {
		t.Fatalf("concurrent call error = %v", err)
	}

	close(release)
	if err := <-done; err != nil {
		t.Fatalf("first call: %v", err)
	}
	if ok, err := vm.CallOnFetch("test", "/tmp"); err != nil || !ok {
		t.Fatalf("call after release: ok=%v err=%v", ok, err)
	}
}

// A hook that does not deliver over SMTP must not run password thunks: they
// usually shell out to a secret store that wants the terminal, which the TUI
// cannot provide while a send is in flight.
func TestDeliverOnSendSkipsPasswordThunkWithoutSMTP(t *testing.T) {
	vm := NewLuaRuntime(io.Discard)
	defer vm.Close()
	source := `return {
  profiles = { p = { maildir = "/tmp",
    smtp = { host = "smtp", password = function() error("gopass timed out") end } } },
  on_send = function(profile, mail) mail.headers["X-Send"] = "yes"; return true end,
}`
	if err := vm.Load(source); err != nil {
		t.Fatal(err)
	}
	delivered, ok, err := vm.DeliverOnSend("p", Mail{From: "A <a@b>", To: "C <c@d>", BodyText: "x", Headers: map[string]string{}})
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if delivered.Headers["X-Send"] != "yes" {
		t.Fatalf("on_send did not run: %#v", delivered.Headers)
	}
	if vm.smtp.Password != "" {
		t.Fatalf("password resolved without SMTP delivery: %q", vm.smtp.Password)
	}
}

// send_smtp() is the point where the password is needed, so the thunk runs
// there and its failure is reported as a result table the hook can inspect.
func TestSendSMTPBuiltinResolvesPasswordLazily(t *testing.T) {
	for _, test := range []struct {
		name     string
		password string
		want     string
	}{
		{name: "resolved", password: `function() return "secret" end`, want: ""},
		{name: "thunk error", password: `function() error("secret unavailable") end`, want: "secret unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			vm := NewLuaRuntime(io.Discard)
			defer vm.Close()
			source := `return {
  profiles = { p = { maildir = "/tmp",
    smtp = { host = "127.0.0.1", port = 1, password = ` + test.password + ` } } },
  on_send = function(profile, mail)
    send_result = send_smtp(mail_to_rfc2822(mail))
    return true
  end,
}`
			if err := vm.Load(source); err != nil {
				t.Fatal(err)
			}
			if _, ok, err := vm.DeliverOnSend("p", Mail{From: "A <a@b>", To: "C <c@d>", BodyText: "x", Headers: map[string]string{}}); err != nil || !ok {
				t.Fatalf("ok=%v err=%v", ok, err)
			}
			result, ok := vm.r.GlobalEnv().Get(rt.StringValue("send_result")).TryTable()
			if !ok {
				t.Fatal("send_smtp result missing")
			}
			if success, _ := result.Get(rt.StringValue("ok")).TryBool(); success {
				t.Fatal("send_smtp reported success against an unused port")
			}
			message, _ := result.Get(rt.StringValue("error")).TryString()
			if test.want == "" {
				if vm.smtp.Password != "secret" {
					t.Fatalf("password thunk not resolved: %q", vm.smtp.Password)
				}
				if message == "" {
					t.Fatal("send_smtp returned no error")
				}
				return
			}
			if !strings.Contains(message, test.want) {
				t.Fatalf("error = %q, want %q", message, test.want)
			}
		})
	}
}
