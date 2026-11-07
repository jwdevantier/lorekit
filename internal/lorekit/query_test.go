package lorekit

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestQueryGrammarAndFTS(t *testing.T) {
	tests := map[string]string{
		"hello":                          `"hello"*`,
		`"hello world"`:                  `"hello world"`,
		"from:alice":                     `from:"alice"`,
		`subject:"meeting notes"`:        `subject:"meeting notes"`,
		"a:me@example.com":               `(from:"me@example.com" OR to:"me@example.com" OR cc:"me@example.com")`,
		"dfn:tools/testing/radix-tree/*": `body:"tools/testing/radix-tree"`,
		"xyz:hello":                      `"hello"*`,
	}
	for input, want := range tests {
		e, err := ParseQuery(input)
		if err != nil {
			t.Fatalf("%s: %v", input, err)
		}
		got, err := FTSLeaf(e)
		if err != nil || got != want {
			t.Errorf("%s: got %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"", "hello world", `"unclosed`, "(hello", "AND", "date:..", "date:3x.."} {
		if _, err := ParseQuery(input); err == nil {
			t.Errorf("%q should fail", input)
		}
	}
	e, err := ParseQuery("a OR b AND NOT c")
	if err != nil || e.Kind != OrExpr || e.Right.Kind != AndExpr || e.Right.Right.Kind != NotExpr {
		t.Fatalf("precedence: %#v, %v", e, err)
	}
}

func TestDateSemantics(t *testing.T) {
	now := time.Unix(10_000_000, 0)
	for input, want := range map[string][2]int64{
		"date:3d..":   {now.Unix() - 3*86400, now.Unix()},
		"date:..1w":   {0, now.Unix() - 7*86400},
		"date:2w..1w": {now.Unix() - 14*86400, now.Unix() - 7*86400},
	} {
		e, err := ParseQuery(input)
		if err != nil {
			t.Fatal(err)
		}
		start, end := e.Date.Resolve(now)
		if start != want[0] || end != want[1] {
			t.Errorf("%s: [%d,%d], want %v", input, start, end, want)
		}
	}
}

func TestQueryExecutionIncludingNotAndDateOr(t *testing.T) {
	db, dir := testIndexDB(t)
	now := time.Now()
	writeTestMail(t, dir, "new/recent", "recent@example", "Alice <alice@example.com>", "recent", now.Add(-time.Hour))
	writeTestMail(t, dir, "new/old", "old@example", "Bob <bob@example.com>", "old", now.Add(-30*24*time.Hour))
	if _, err := IndexMaildir(context.Background(), db, dir, nil); err != nil {
		t.Fatal(err)
	}

	for query, want := range map[string][]string{
		"NOT from:bob":               {"recent@example"},
		"date:1d.. OR from:bob":      {"recent@example", "old@example"},
		"date:1d.. AND NOT from:bob": {"recent@example"},
		"NOT from:nobody":            {"recent@example", "old@example"},
	} {
		e, err := ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Search(context.Background(), db, e, now, 50)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", query, got, want)
		}
	}
}
