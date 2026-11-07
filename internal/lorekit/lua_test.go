package lorekit

import (
	"io"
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
