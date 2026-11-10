package lorekit

import (
	"io"
	"reflect"
	"strings"
	"testing"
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
	if err := vm.Load(`
return {
  profiles={p={maildir="/tmp",smtp={host="smtp",password=function()
    local result = sh({"sh", "-c", "printf 'secret\\n'"})
    return result.stdout
  end}}},
  on_send=function() return true end,
}`); err != nil {
		t.Fatal(err)
	}
	if _, err := vm.ResolveAllProfiles(); err != nil {
		t.Fatal(err)
	}
	_, ok, err := vm.DeliverOnSend("p", Mail{From: "a@b", To: "c@d", Headers: map[string]string{}})
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if vm.smtp.Password != "secret" {
		t.Fatalf("smtp=%#v", vm.smtp)
	}
}
