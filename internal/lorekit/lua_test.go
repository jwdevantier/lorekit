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
