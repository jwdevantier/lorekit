package lorekit

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func coreParent() Mail {
	return Mail{From: "Alice <alice@example.com>", To: "list@example.com",
		Cc: "bob@example.com, carol@example.com", Subject: "[PATCH v2] Fix memory leak",
		Date: "2024-01-15T10:30:00+00:00", MessageID: "<abc@def>",
		References: "<parent@def> <other@def>", BodyText: "This patch fixes...\n"}
}

func TestCoreReplyRecipientSemantics(t *testing.T) {
	tests := []struct {
		name, to, cc, want string
	}{
		{"new_reply_basic", "list@example.com", "bob@example.com, carol@example.com", "list@example.com, bob@example.com, carol@example.com"},
		{"new_reply_sender_in_to_not_cc", "list@example.com, alice@example.com", "bob@example.com, carol@example.com", "list@example.com, bob@example.com, carol@example.com"},
		{"new_reply_removes_self_from_cc", "list@example.com", "riccardo@defmacro.it, bob@example.com", "list@example.com, bob@example.com"},
		{"new_reply_removes_self_from_cc_angle_form", "list@example.com", "Riccardo Maffulli <riccardo@defmacro.it>, bob@example.com", "list@example.com, bob@example.com"},
		{"new_reply_empty_to_sender_becomes_to", "", "bob@example.com, carol@example.com", "bob@example.com, carol@example.com"},
		{"new_reply_empty_cc_stays_merged", "list@example.com", "", "list@example.com"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			parent := coreParent()
			parent.To, parent.Cc = test.to, test.cc
			reply := NewReply(parent, "Riccardo", "riccardo@defmacro.it")
			if reply.From != "Riccardo <riccardo@defmacro.it>" || reply.To != parent.From || reply.Cc != test.want {
				t.Fatalf("reply: %#v", reply)
			}
		})
	}
}

func TestCoreReplySubjectAndBody(t *testing.T) {
	for _, test := range []struct{ name, subject, want string }{
		{"new_reply_basic", "patch", "Re: patch"},
		{"no_double_re_prefix", "Re: Already a reply", "Re: Already a reply"},
		{"case_insensitive_re_detection", "RE: Mixed case", "RE: Mixed case"},
	} {
		t.Run(test.name, func(t *testing.T) {
			parent := coreParent()
			parent.Subject = test.subject
			if got := NewReply(parent, "Bob", "bob@example.com").Subject; got != test.want {
				t.Fatalf("got %q want %q", got, test.want)
			}
		})
	}
	t.Run("new_reply_no_message_id", func(t *testing.T) {
		parent := coreParent()
		parent.MessageID, parent.References = "", ""
		reply := NewReply(parent, "Bob", "bob@example.com")
		if reply.InReplyTo != "" || reply.References != "" {
			t.Fatalf("unexpected reply links: %#v", reply)
		}
	})
	t.Run("format_reply_body_wraps_lines", func(t *testing.T) {
		parent := coreParent()
		parent.BodyText = "Line one\nLine two\n"
		body := NewReply(parent, "Bob", "bob@example.com").BodyText
		for _, want := range []string{"On 2024-01-15T10:30:00+00:00, Alice <alice@example.com> wrote:", "> Line one", "> Line two"} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %q in %q", want, body)
			}
		}
	})
	t.Run("format_reply_body_empty_line", func(t *testing.T) {
		parent := coreParent()
		parent.BodyText = "Hello\n\nWorld\n"
		body := NewReply(parent, "Bob", "bob@example.com").BodyText
		for _, want := range []string{"> Hello", ">\n", "> World"} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %q in %q", want, body)
			}
		}
	})
}

func TestCoreRFC2822(t *testing.T) {
	t.Run("to_rfc2822_basic", func(t *testing.T) {
		m := Mail{From: "Bob <bob@example.com>", To: "Alice <alice@example.com>", Cc: "list@example.com",
			Subject: "Re: Test", Date: "Thu, 29 May 2025 10:00:00 +0000", MessageID: "<test@localhost>",
			InReplyTo: "<parent@example.com>", References: "<grandparent@example.com> <parent@example.com>",
			BodyText: "Hello\n", Headers: map[string]string{"X-Custom": "value"}}
		raw := m.ToRFC2822()
		for _, want := range []string{"Date: Thu, 29 May 2025 10:00:00 +0000\n", "From: Bob <bob@example.com>\n",
			"To: Alice <alice@example.com>\n", "Cc: list@example.com\n", "Subject: Re: Test\n",
			"Message-ID: <test@localhost>\n", "In-Reply-To: <parent@example.com>\n",
			"References: <grandparent@example.com> <parent@example.com>\n", "MIME-Version: 1.0\n",
			"Content-Type: text/plain; charset=utf-8\n", "X-Mailer: neolore\n", "X-Custom: value\n", "\nHello\n"} {
			if !strings.Contains(raw, want) {
				t.Errorf("missing %q", want)
			}
		}
		if strings.Contains(raw, "Bcc:") {
			t.Error("empty Bcc emitted")
		}
	})
	t.Run("to_rfc2822_brackets_bare_reply_ids", func(t *testing.T) {
		raw := (Mail{From: "Bob <bob@example.com>", To: "Alice <alice@example.com>", Subject: "Re: Test",
			Date: "Thu, 29 May 2025 10:00:00 +0000", MessageID: "gen.0-bob@example.com",
			InReplyTo: "parent@example.com", References: "grandparent@example.com parent@example.com"}).ToRFC2822()
		for _, want := range []string{"Message-ID: <gen.0-bob@example.com>\n", "In-Reply-To: <parent@example.com>\n",
			"References: <grandparent@example.com> <parent@example.com>\n"} {
			if !strings.Contains(raw, want) {
				t.Errorf("missing %q in %s", want, raw)
			}
		}
	})
	for _, name := range []string{"to_rfc2822_blank_date_and_msgid_are_generated", "to_rfc2822_minimal"} {
		t.Run(name, func(t *testing.T) {
			m := Mail{From: "A <a@b>", To: "C <c@d>", Subject: "Hello", BodyText: "Body\n"}
			if name == "to_rfc2822_blank_date_and_msgid_are_generated" {
				m.Date = "   "
			}
			raw := m.ToRFC2822()
			for _, want := range []string{"Date: ", "Message-ID: <", "@b>", "MIME-Version: 1.0", "Content-Type: text/plain; charset=utf-8", "X-Mailer: neolore"} {
				if !strings.Contains(raw, want) {
					t.Errorf("missing %q", want)
				}
			}
			if strings.Contains(raw, "Date: \n") || strings.Contains(raw, "In-Reply-To:") || strings.Contains(raw, "References:") || strings.Contains(raw, "Cc:") {
				t.Fatalf("bad generated/minimal headers: %s", raw)
			}
		})
	}
	t.Run("to_rfc2822_user_overrides_mime_headers", func(t *testing.T) {
		raw := (Mail{From: "A <a@b>", To: "C <c@d>", Subject: "Hello", Date: "now", MessageID: "id@b",
			Headers: map[string]string{"Content-Type": "text/html", "X-Mailer": "custom"}}).ToRFC2822()
		if strings.Count(raw, "Content-Type:") != 1 || !strings.Contains(raw, "Content-Type: text/html\n") ||
			strings.Count(raw, "X-Mailer:") != 1 || !strings.Contains(raw, "X-Mailer: custom\n") {
			t.Fatalf("override failed: %s", raw)
		}
	})
}

func TestCoreMessageIDAndRaw(t *testing.T) {
	for _, test := range []struct {
		name, from string
		pattern    *regexp.Regexp
	}{
		{"generate_message_id_format", "alice@example.com", regexp.MustCompile(`^<\d{14}\.\d+-alice@example\.com>$`)},
		{"generate_message_id_no_at", "not-an-email", regexp.MustCompile(`^<\d{14}\.\d+-unknown@localhost>$`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			if id := generateMessageID(test.from); !test.pattern.MatchString(id) {
				t.Fatalf("bad id %q", id)
			}
		})
	}
	t.Run("from_raw_round_trip", func(t *testing.T) {
		original := NewReply(coreParent(), "Bob", "bob@example.com")
		parsed, err := MailFromRaw([]byte(original.ToRFC2822()))
		if err != nil {
			t.Fatal(err)
		}
		if parsed.To != original.To || parsed.Subject != original.Subject ||
			parsed.MessageID != strings.Trim(original.MessageID, "<>") {
			t.Fatalf("round trip: %#v", parsed)
		}
	})
	t.Run("draft_id_uses_message_id", func(t *testing.T) {
		if got := (Mail{MessageID: "<stable@id>"}).DraftID(); got != "<stable@id>" {
			t.Fatal(got)
		}
	})
}

func TestCoreMaildirFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Drafts")
	path, err := SaveDraft(dir, "<a/b@example>", []byte("v1"))
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "v1" {
		t.Fatal(string(raw))
	}
	path2, err := SaveDraft(dir, "<a/b@example>", []byte("v2"))
	if err != nil || path != path2 {
		t.Fatalf("%s %s %v", path, path2, err)
	}
	drafts, err := ListDrafts(dir)
	if err != nil || len(drafts) != 1 || drafts[0] != path {
		t.Fatalf("%v %v", drafts, err)
	}
	if err := DeleteDraft(dir, "<a/b@example>"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("draft remains: %v", err)
	}

	maildir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(maildir, "new", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{"new/a": "a", "new/.hidden": "x", "new/nested/b": "b", "cur/c:2,S": "c"} {
		p := filepath.Join(maildir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := CollectMailFiles(maildir)
	if err != nil || len(files) != 3 {
		t.Fatalf("%v %v", files, err)
	}
	files, err = CollectMailFiles(filepath.Join(maildir, "missing"))
	if err != nil || len(files) != 0 {
		t.Fatalf("missing: %v %v", files, err)
	}
}

func TestCoreMessageParsing(t *testing.T) {
	raw := []byte("Message-ID: <id@example>\r\nFrom: Alice Example <alice@example.com>\r\nTo: Bob <bob@example.com>, carol@example.com\r\nList-Id: List <list.example.org>\r\nSubject: hello\r\nReferences: <a@x> <b@x>\r\nIn-Reply-To: <b@x>\r\nDate: Thu, 01 Jan 2026 00:00:00 +0000\r\n\r\nbody\r\n")
	msg, err := parseIndexedMessage(raw)
	if err != nil {
		t.Fatal(err)
	}
	if msg.MessageID != "id@example" || msg.Subject != "hello" || msg.References != "a@x b@x" || msg.InReplyTo != "b@x" || msg.ListID != "List <list.example.org>" ||
		!strings.Contains(msg.From, "alice@example.com") || !strings.Contains(msg.To, "bob@example.com") || !strings.Contains(msg.To, "carol@example.com") || msg.Body != "body\r\n" {
		t.Fatalf("parsed: %#v", msg)
	}
	noList, err := parseIndexedMessage([]byte("Message-ID: <x@y>\n\nbody\n"))
	if err != nil || noList.ListID != "" {
		t.Fatalf("%#v %v", noList, err)
	}
	for _, test := range []struct{ value, want string }{
		{"Alice <alice@example.com>", "alice@example.com"}, {"alice@example.com", "alice@example.com"},
		{"  alice@example.com  ", "alice@example.com"}, {"Alice alice@example.com", "Alice alice@example.com"},
	} {
		if got := bareEmail(test.value); got != test.want {
			t.Errorf("bareEmail(%q)=%q want %q", test.value, got, test.want)
		}
	}
}

func TestCoreSchemaAndStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "index.db")
	db, err := OpenIndex(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := InitSchema(db); err != nil {
		t.Fatal(err)
	}
	if n, err := MessageCount(db); err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}
	var version, mmap int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != SchemaVersion {
		t.Fatalf("%d %v", version, err)
	}
	if err := db.QueryRow(`PRAGMA mmap_size`).Scan(&mmap); err != nil || mmap <= 0 {
		t.Fatalf("%d %v", mmap, err)
	}
	if msgs, err := LoadThreadMessages(context.Background(), db); err != nil || len(msgs) != 0 {
		t.Fatalf("%v %v", msgs, err)
	}
	if msgs, err := LoadMessagesByIDs(context.Background(), db, nil); err != nil || len(msgs) != 0 {
		t.Fatalf("%v %v", msgs, err)
	}
	db.Close()
	db, err = OpenIndex(path)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	old, err := OpenIndex(filepath.Join(t.TempDir(), "old.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`PRAGMA user_version=1; INSERT INTO mail_ndx(message_id,filename) VALUES('old','old')`); err != nil {
		t.Fatal(err)
	}
	if err := InitSchema(old); err != nil {
		t.Fatal(err)
	}
	if n, _ := MessageCount(old); n != 0 {
		t.Fatalf("old data survived rebuild: %d", n)
	}
	old.Close()

	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if db, err := OpenIndex(filepath.Join(blocker, "index.db")); err == nil {
		db.Close()
		t.Fatal("expected create-dir error")
	}
}

func TestCoreIndexerEmptyAndProgress(t *testing.T) {
	db, dir := testIndexDB(t)
	if n, err := IndexMaildir(context.Background(), db, dir, nil); err != nil || n != 0 {
		t.Fatalf("%d %v", n, err)
	}
	for i, id := range []string{"a@example", "b@example"} {
		writeTestMail(t, dir, "new/"+id, id, "Alice <a@example.com>", id, time.Now().Add(time.Duration(i)*time.Second))
	}
	var calls [][2]int
	n, err := IndexMaildir(context.Background(), db, dir, func(scanned, total int) { calls = append(calls, [2]int{scanned, total}) })
	if err != nil || n != 2 || len(calls) != 1 || calls[0] != [2]int{2, 2} {
		t.Fatalf("n=%d calls=%v err=%v", n, calls, err)
	}
	msgs, err := LoadMessagesByIDs(context.Background(), db, []string{"a@example"})
	if err != nil || len(msgs) != 1 || msgs[0].MessageID != "a@example" {
		t.Fatalf("%v %v", msgs, err)
	}
}

func TestCoreConfigPaths(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/tmp/lorebird-xdg-test")
	dir, err := ConfigDir()
	if err != nil || dir != "/tmp/lorebird-xdg-test/lorebird" {
		t.Fatalf("%q %v", dir, err)
	}
	path, err := ConfigPath()
	if err != nil || path != "/tmp/lorebird-xdg-test/lorebird/config.lua" {
		t.Fatalf("%q %v", path, err)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	if dir, err := ConfigDir(); err != nil || !strings.HasSuffix(dir, "/.config/lorebird") {
		t.Fatalf("%q %v", dir, err)
	}
}

func TestPrintThreadWritesPerMessageLines(t *testing.T) {
	threads := ThreadMessages([]ThreadMessage{{MessageID: "a", Subject: "s"}, {MessageID: "b", References: []string{"a"}, Subject: "Re: s"}})
	var out bytes.Buffer
	for _, root := range threads {
		if err := PrintThread(&out, root, 0, 10); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Count(out.String(), "\n") != 2 || !strings.Contains(out.String(), "a\n") || !strings.Contains(out.String(), "  b\n") {
		t.Fatalf("%q", out.String())
	}
}
