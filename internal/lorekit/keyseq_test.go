package lorekit

import (
	"reflect"
	"testing"
)

func TestParseKeySequence(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{input: "b<spc>c", want: []string{"b", "space", "c"}},
		{input: "<C-x>", want: []string{"ctrl+x"}},
		{input: "<C-A-x>", want: []string{"ctrl+alt+x"}},
		{input: "<S-Tab>", want: []string{"shift+tab"}},
		{input: "<enter><esc><bs>", want: []string{"enter", "esc", "backspace"}},
		{input: "<up><PgDn><F12>", want: []string{"up", "pgdown", "f12"}},
		{input: "<lt><lt>", want: []string{"<", "<"}},
		{input: "é<F1>", want: []string{"é", "f1"}},
		{input: "b c", want: []string{"b", "space", "c"}},
	}
	for _, test := range tests {
		t.Run(test.input, func(t *testing.T) {
			got, err := ParseKeySequence(test.input)
			if err != nil || !reflect.DeepEqual(got, test.want) {
				t.Fatalf("ParseKeySequence(%q) = %v, %v; want %v", test.input, got, err, test.want)
			}
		})
	}
}

func TestParseKeySequenceErrors(t *testing.T) {
	for _, input := range []string{"", "<C-x", "<wat>", "<C->", "<C-q-x>", "<S-a>", "a\tb"} {
		t.Run(input, func(t *testing.T) {
			if _, err := ParseKeySequence(input); err == nil {
				t.Fatalf("ParseKeySequence(%q) unexpectedly succeeded", input)
			}
		})
	}
}

func TestFormatKeySequence(t *testing.T) {
	sequence, err := ParseKeySequence("b<spc><C-x><lt><enter>")
	if err != nil {
		t.Fatal(err)
	}
	if got := FormatKeySequence(sequence); got != "b<spc><ctrl+x><lt><enter>" {
		t.Fatalf("FormatKeySequence = %q", got)
	}
}
