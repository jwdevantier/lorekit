package lorekit

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func requireQuery(t *testing.T, input string) *Expr {
	t.Helper()
	e, err := ParseQuery(input)
	if err != nil {
		t.Fatalf("%q: %v", input, err)
	}
	return e
}

func TestCoreQueryASTParity(t *testing.T) {
	tests := []struct {
		name, input   string
		kind          ExprKind
		prefix, value string
	}{
		{"parse_bare_word", "hello", WordExpr, "", "hello"},
		{"parse_field_unquoted", "from:alice", FieldExpr, "from", "alice"},
		{"parse_field_quoted_value", `subject:"meeting notes"`, FieldExpr, "subject", "meeting notes"},
		{"parse_quoted_phrase", `"hello world"`, PhraseExpr, "", "hello world"},
		{"parse_parens", "(hello)", WordExpr, "", "hello"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := requireQuery(t, test.input)
			if e.Kind != test.kind || e.Prefix != test.prefix || e.Value != test.value {
				t.Fatalf("%#v", e)
			}
		})
	}
	for _, test := range []struct {
		name, input string
		kind        ExprKind
		left, right ExprKind
	}{
		{"parse_not", "NOT hello", NotExpr, WordExpr, 0},
		{"parse_not_field", "NOT from:bob", NotExpr, FieldExpr, 0},
		{"parse_simple_and", "hello AND world", AndExpr, WordExpr, WordExpr},
		{"parse_simple_or", "hello OR world", OrExpr, WordExpr, WordExpr},
		{"parse_three_way_and", "a AND b AND c", AndExpr, AndExpr, WordExpr},
		{"parse_paren_group_or", "(hello OR world)", OrExpr, WordExpr, WordExpr},
		{"and_binds_tighter_than_or", "a OR b AND c", OrExpr, WordExpr, AndExpr},
		{"complex_field_and_group", "from:alice AND (subject:foo OR subject:bar)", AndExpr, FieldExpr, OrExpr},
		{"complex_with_not", "NOT from:bob AND subject:hello", AndExpr, NotExpr, FieldExpr},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := requireQuery(t, test.input)
			if e.Kind != test.kind || e.Left == nil || e.Left.Kind != test.left || (test.right != 0 && (e.Right == nil || e.Right.Kind != test.right)) {
				t.Fatalf("%#v", e)
			}
		})
	}
	for _, input := range []string{`"unclosed`, "(hello", "AND", "and", "or", "not", "hello world"} {
		if _, err := ParseQuery(input); err == nil {
			t.Errorf("%q should be rejected", input)
		}
	}
	for _, input := range []string{"hello AND world", "hello and world", "hello And world", "hello OR world", "hello or world", "NOT hello", "not hello", "Not hello"} {
		requireQuery(t, input)
	}
}

func TestCoreQueryDateParity(t *testing.T) {
	now := time.Unix(100_000_000, 0)
	tests := []struct {
		name, input string
		start, end  int64
	}{
		{"parse_date_open_start", "date:3d..", now.Unix() - 3*86400, now.Unix()},
		{"parse_date_open_end", "date:..1w", 0, now.Unix() - 7*86400},
		{"parse_date_bounded", "date:2w..1w", now.Unix() - 14*86400, now.Unix() - 7*86400},
		{"parse_date_zero_all_time", "date:0d..", now.Unix(), now.Unix()},
		{"parse_date_mixed_units", "date:1w..3d", now.Unix() - 7*86400, now.Unix() - 3*86400},
		{"parse_date_minutes_and_hours", "date:30m..1h", now.Unix() - 3600, now.Unix() - 1800},
		{"parse_date_months", "date:6mo..", now.Unix() - 6*30*86400, now.Unix()},
		{"parse_date_years", "date:..2y", 0, now.Unix() - 2*365*86400},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			e := requireQuery(t, test.input)
			start, end := e.Date.Resolve(now)
			if start != test.start || end != test.end {
				t.Fatalf("[%d,%d], want [%d,%d]", start, end, test.start, test.end)
			}
		})
	}
	if e := requireQuery(t, "hello AND date:3d.."); e.Kind != AndExpr || e.Right.Kind != DateExpr {
		t.Fatalf("%#v", e)
	}
}

func TestCoreQueryFTSParity(t *testing.T) {
	tests := []struct{ name, input, want string }{
		{"fts5_word", "hello", `"hello"*`},
		{"fts5_phrase", `"hello world"`, `"hello world"`},
		{"fts5_subject_prefix", "s:hello", `subject:"hello"`},
		{"fts5_from_prefix", "from:alice", `from:"alice"`},
		{"fts5_field_phrase", `subject:"meeting notes"`, `subject:"meeting notes"`},
		{"fts5_addr_prefix_spans_from_to_cc", "a:me@example.com", `(from:"me@example.com" OR to:"me@example.com" OR cc:"me@example.com")`},
		{"fts5_list_prefix", "l:linux-nvme.lists.infradead.org", `list_id:"linux-nvme.lists.infradead.org"`},
		{"fts5_dfn_prefix_is_body_phrase", "dfn:lib/xarray.c", `body:"lib/xarray.c"`},
		{"fts5_dfn_prefix_is_body_phrase_file", "file:include/linux/idr.h", `body:"include/linux/idr.h"`},
		{"fts5_dfn_prefix_is_body_phrase_path", "path:lib/idr.c", `body:"lib/idr.c"`},
		{"fts5_dfn_strips_trailing_glob", "dfn:tools/testing/radix-tree/*", `body:"tools/testing/radix-tree"`},
		{"fts5_dfn_strips_trailing_slash", "dfn:tools/testing/radix-tree/", `body:"tools/testing/radix-tree"`},
		{"fts5_unknown_prefix_all_columns", "xyz:hello", `"hello"*`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := FTSLeaf(requireQuery(t, test.input))
			if err != nil || got != test.want {
				t.Fatalf("got %q %v want %q", got, err, test.want)
			}
		})
	}
	e := requireQuery(t, "(dfn:lib/xarray.c OR dfn:include/linux/xarray.h) AND date:10y..")
	left, err := FTSLeaf(e.Left.Left)
	if err != nil || left != `body:"lib/xarray.c"` {
		t.Fatalf("%q %v", left, err)
	}
	right, err := FTSLeaf(e.Left.Right)
	if err != nil || right != `body:"include/linux/xarray.h"` || e.Right.Kind != DateExpr {
		t.Fatalf("%q %v %#v", right, err, e)
	}
	if _, err := FTSLeaf(requireQuery(t, "a AND b")); err == nil {
		t.Fatal("composite AND unexpectedly treated as a leaf")
	}
	if _, err := FTSLeaf(requireQuery(t, "NOT spam")); err == nil {
		t.Fatal("NOT unexpectedly treated as a leaf")
	}
	if _, err := FTSLeaf(requireQuery(t, "date:3d..")); err == nil {
		t.Fatal("date unexpectedly treated as a leaf")
	}
}

func TestCoreQueryBuildAndAllSemantics(t *testing.T) {
	db, dir := testIndexDB(t)
	now := time.Now()
	writeTestMail(t, dir, "new/recent", "recent@example", "Alice <alice@example.com>", "recent hello", now.Add(-time.Hour))
	writeTestMail(t, dir, "new/old", "old@example", "Bob <bob@example.com>", "old hello", now.Add(-30*24*time.Hour))
	if _, err := IndexMaildir(context.Background(), db, dir, nil); err != nil {
		t.Fatal(err)
	}
	all, err := allMessageIDs(context.Background(), db)
	if err != nil || len(all) != 2 {
		t.Fatalf("%v %v", all, err)
	}
	for input, want := range map[string][]string{
		"hello AND date:1d..": {"recent@example"},
		"hello":               {"recent@example", "old@example"},
		"recent AND absent":   {},
		"NOT hello":           {},
	} {
		ids, err := Search(context.Background(), db, requireQuery(t, input), now, 50)
		if err != nil {
			t.Fatalf("%q: %v", input, err)
		}
		if len(want) == 0 {
			want = []string{}
		}
		if !reflect.DeepEqual(ids, want) {
			t.Errorf("%q: got %v want %v", input, ids, want)
		}
	}
}
