package lorekit

import (
	"fmt"
	"reflect"
	"sort"
	"testing"
)

func tm(id, subject string, refs ...string) ThreadMessage {
	return ThreadMessage{MessageID: id, Subject: subject, References: refs}
}

func collectThreadIDs(threads []*ThreadNode) [][]string {
	out := make([][]string, len(threads))
	var walk func(*ThreadNode, int)
	walk = func(node *ThreadNode, root int) {
		if node.Message != nil {
			out[root] = append(out[root], node.Message.MessageID)
		}
		for _, child := range node.Children {
			walk(child, root)
		}
	}
	for i, root := range threads {
		walk(root, i)
	}
	return out
}

func TestCoreBareSubjectParity(t *testing.T) {
	tests := []struct{ name, input, want string }{
		{"subj_no_prefix", "Hello world", "Hello world"},
		{"subj_simple_re", "Re: Hello", "Hello"},
		{"subj_uppercase_re", "RE: Hello", "Hello"},
		{"subj_mixed_case_re", "rE: Hello", "Hello"},
		{"subj_numbered_re", "Re[5]: Hello", "Hello"},
		{"subj_chained_re_prefixes", "Re: Re[4]: Re: Hello", "Hello"},
		{"subj_only_prefix_no_content", "Re: ", ""},
		{"subj_only_re_with_colon", "Re:", ""},
		{"subj_leading_whitespace", "   Re: Hello", "Hello"},
		{"subj_empty_string", "", ""},
		{"subj_whitespace_only", "   ", ""},
		{"subj_not_a_re_prefix", "Regarding: Hello", "Regarding: Hello"},
		{"subj_re_in_middle_of_word", "Care: Hello", "Care: Hello"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := BareSubject(test.input); got != test.want {
				t.Fatalf("got %q want %q", got, test.want)
			}
		})
	}
}

func TestCoreThreadShapesParity(t *testing.T) {
	tests := []struct {
		name         string
		messages     []ThreadMessage
		roots, count int
		ids          []string
	}{
		{"empty_input", nil, 0, 0, nil},
		{"single_message", []ThreadMessage{tm("a", "Hello")}, 1, 1, []string{"a"}},
		{"linear_thread_by_references", []ThreadMessage{tm("a", "Hello"), tm("b", "Re: Hello", "a"), tm("c", "Re: Hello", "a", "b")}, 1, 3, []string{"a", "b", "c"}},
		{"diamond_references", []ThreadMessage{tm("c", "Re: Topic", "a", "b"), tm("a", "Topic"), tm("b", "Re: Topic")}, 1, 3, nil},
		{"ghost_parent_single_child", []ThreadMessage{tm("b", "Re: Hello", "a")}, 1, 1, []string{"b"}},
		{"ghost_chain_single_child", []ThreadMessage{tm("c", "Re: Hello", "a", "b")}, 1, 1, []string{"c"}},
		{"ghost_with_multiple_children_kept", []ThreadMessage{tm("x", "Re: Topic", "a"), tm("y", "Re: Topic", "a")}, 1, 2, nil},
		{"subject_based_grouping_siblings", []ThreadMessage{tm("1", "Meeting notes"), tm("2", "Re: Meeting notes"), tm("3", "Re: Re: Meeting notes")}, 1, 3, nil},
		{"subject_grouping_with_ghost_root", []ThreadMessage{tm("x", "Re: Topic", "ghost"), tm("y", "Re: Re: Topic", "ghost"), tm("z", "Topic")}, 1, 3, nil},
		{"different_subjects_not_grouped", []ThreadMessage{tm("a", "Hello"), tm("b", "World")}, 2, 2, nil},
		{"references_beat_subject", []ThreadMessage{tm("a", "Re: Hello", "b"), tm("b", "Hello")}, 1, 2, []string{"b", "a"}},
		{"message_without_id", []ThreadMessage{tm("", "Topic"), tm("", "Re: Topic")}, 1, 2, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			threads := ThreadMessages(test.messages)
			ids := collectThreadIDs(threads)
			if len(threads) != test.roots || CountMessages(threads) != test.count {
				t.Fatalf("roots=%d ids=%v", len(threads), ids)
			}
			if test.ids != nil && (len(ids) != 1 || !reflect.DeepEqual(ids[0], test.ids)) {
				t.Fatalf("ids=%v want=%v", ids, test.ids)
			}
		})
	}
}

func TestCoreIndependentThreadsParity(t *testing.T) {
	threads := ThreadMessages([]ThreadMessage{tm("x", "Alpha"), tm("y", "Re: Alpha", "x"), tm("p", "Beta"), tm("q", "Gamma")})
	ids := collectThreadIDs(threads)
	if len(ids) != 3 {
		t.Fatalf("%v", ids)
	}
	for i := range ids {
		sort.Strings(ids[i])
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i][0] < ids[j][0] })
	want := [][]string{{"p"}, {"q"}, {"x", "y"}}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("got %v want %v", ids, want)
	}
}

func TestCoreThreadOrderIndependenceParity(t *testing.T) {
	chain := []ThreadMessage{tm("a", "T"), tm("b", "Re: T", "a"), tm("c", "Re: T", "a", "b"), tm("d", "Re: T", "a", "b", "c")}
	forward := collectThreadIDs(ThreadMessages(chain))
	reversed := append([]ThreadMessage(nil), chain...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	backward := collectThreadIDs(ThreadMessages(reversed))
	want := [][]string{{"a", "b", "c", "d"}}
	if !reflect.DeepEqual(forward, want) || !reflect.DeepEqual(backward, want) {
		t.Fatalf("forward=%v backward=%v", forward, backward)
	}

	messages := make([]ThreadMessage, 0, 200*25)
	for thread := 0; thread < 200; thread++ {
		for k := 0; k < 25; k++ {
			refs := make([]string, k)
			for j := range refs {
				refs[j] = fmt.Sprintf("t%dm%d", thread, j)
			}
			messages = append(messages, tm(fmt.Sprintf("t%dm%d", thread, k), fmt.Sprintf("thread %d", thread), refs...))
		}
	}
	if roots := len(ThreadMessages(messages)); roots != 200 {
		t.Fatalf("forward roots=%d", roots)
	}
	for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
		messages[i], messages[j] = messages[j], messages[i]
	}
	if roots := len(ThreadMessages(messages)); roots != 200 {
		t.Fatalf("reverse roots=%d", roots)
	}
}

func TestCoreThreadCountSkipsGhosts(t *testing.T) {
	threads := ThreadMessages([]ThreadMessage{tm("a", "Hello"), tm("b", "Re: Hello", "a"), tm("c", "Re: Hello", "a", "b")})
	if len(threads) != 1 || CountMessages(threads) != 3 {
		t.Fatalf("%v", collectThreadIDs(threads))
	}
}
