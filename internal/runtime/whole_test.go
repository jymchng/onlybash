package runtime

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// Card #457: /rewind goes back before a summary, also through two of them,
// and brings back no more than it must.
func TestWholeConversation(t *testing.T) {
	n := 0
	complete := func(context.Context, model.Request) (*model.Response, error) {
		n++
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: "<summary>S" + strconv.Itoa(n) + "</summary>"}}, nil
	}
	fresh := func(t *testing.T) (*Transcript, func(...string), func()) {
		n = 0
		tr := NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
		say := func(texts ...string) {
			for _, s := range texts {
				tr.Append(TranscriptEntry{Role: model.RoleUser, Content: s, TaskID: "t" + s})
				tr.Append(TranscriptEntry{Role: model.RoleAssistant, Content: "answer " + s + strings.Repeat(" word", 200)})
			}
		}
		compact := func() {
			t.Helper()
			if _, err := CompactWith(context.Background(), complete, "m", tr, CompactOptions{Trigger: CompactAuto}); err != nil {
				t.Fatal(err)
			}
		}
		return tr, say, compact
	}
	prompts := func(entries []TranscriptEntry) string {
		var out []string
		for _, e := range entries {
			if e.Role != model.RoleUser {
				continue
			}
			s := e.Content
			if _, after, ok := strings.Cut(s, "Summary:\n"); ok {
				s = after[:2]
			}
			out = append(out, s)
		}
		return strings.Join(out, " ")
	}
	whole := func(t *testing.T, tr *Transcript) []TranscriptEntry {
		t.Helper()
		list, err := WholeConversation(tr)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]TranscriptEntry, len(list))
		for i := range list {
			out[i] = list[i].TranscriptEntry
		}
		return out
	}

	for to, want := range map[string]string{"6": "S2 5", "5": "S2", "4": "S1 3", "3": "S1", "2": "1", "1": ""} {
		tr, say, compact := fresh(t)
		say("1", "2")
		compact()
		say("3", "4")
		compact()
		say("5", "6")
		if got := prompts(tr.Entries()); got != "S2 5 6" {
			t.Fatalf("the conversation is %q", got)
		}
		all := whole(t, tr)
		if got := prompts(all); got != "1 2 3 4 5 6" {
			t.Fatalf("the whole conversation is %q", got)
		}
		at := slices.IndexFunc(all, func(e TranscriptEntry) bool { return e.TaskID == "t"+to })
		if err := CutConversation(tr, at); err != nil {
			t.Fatal(err)
		}
		if got := prompts(tr.Entries()); got != want {
			t.Errorf("before %s: %q, want %q", to, got, want)
		}
		// It goes on from there, and what was rewound away is not kept.
		if to == "2" {
			say("2b")
			compact()
			say("3b")
			if got := prompts(whole(t, tr)); got != "1 2b 3b" {
				t.Errorf("after another summary: %q", got)
			}
			if list, err := readSummarized(tr); err != nil || len(list) != 1 {
				t.Errorf("%d summaries are kept, %v", len(list), err)
			}
		}
	}
	// What /compact made is not for /rewind undo, which is for a part.
	tr, say, compact := fresh(t)
	say("1", "2")
	compact()
	if at, err := SummarizedAt(tr); err != nil || !at.IsZero() {
		t.Errorf("undo offers the summary of /compact: %v %v", at, err)
	}
	// Too much to keep: the oldest goes first, and its summary stays.
	defer func(n int) { maxSummarized = n }(maxSummarized)
	maxSummarized = 3000
	say("3", "4")
	compact()
	if got := prompts(whole(t, tr)); got != "S1 3 4" {
		t.Errorf("with little room: %q", got)
	}
}
