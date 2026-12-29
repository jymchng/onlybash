package runtime_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card P14: a summary of a part leaves the rest word for word, and undo puts
// the messages back in its place, also after more was said.
func TestSummaryOfAPart(t *testing.T) {
	t.Parallel()
	summaryOfAPart(t)
}

// The same with a clock that stands still: the clock of Windows says the same
// for a while.
func TestSummariesAtOneMoment(t *testing.T) {
	t.Parallel()
	synctest.Test(t, summaryOfAPart)
}

func summaryOfAPart(t *testing.T) {
	ctx := context.Background()
	long := strings.Repeat(" word", 400)
	tr := runtime.NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
	say := func(role, text string) { tr.Append(runtime.TranscriptEntry{Role: role, Content: text}) }
	for _, n := range []string{"one", "two", "three"} {
		say(model.RoleUser, n)
		say(model.RoleAssistant, "answer "+n+long)
	}
	short := func() string {
		var out []string
		for _, e := range tr.Entries() {
			if runtime.IsPartSummary(e.Content) {
				out = append(out, "SUMMARY")
				continue
			}
			out = append(out, strings.TrimSpace(strings.ReplaceAll(e.Content, " word", "")))
		}
		return strings.Join(out, "|")
	}
	var asked string
	complete := func(_ context.Context, req model.Request) (*model.Response, error) {
		asked = req.Messages[0].Content
		return textTurn(summaryReply, model.Usage{InputTokens: 10, OutputTokens: 5}), nil
	}
	sum := func(part runtime.CompactPart, at int) error {
		_, err := runtime.CompactWith(ctx, complete, "m", tr, runtime.CompactOptions{Trigger: runtime.CompactManual, Part: part, At: at, Instructions: "mind the tests"})
		return err
	}
	check := func(what, want string) {
		t.Helper()
		if got := short(); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	all := "one|answer one|two|answer two|three|answer three"

	if err := sum(runtime.CompactFrom, 2); err != nil {
		t.Fatal(err)
	}
	check("from two", "one|answer one|SUMMARY")
	if strings.Contains(asked, "answer one") || !strings.Contains(asked, "answer two") || !strings.Contains(asked, "mind the tests") {
		t.Errorf("asked about %.300s", asked)
	}
	say(model.RoleUser, "four")
	if err := runtime.UndoSummary(tr); err != nil {
		t.Fatal(err)
	}
	check("undone after more was said", all+"|four")

	// A summary within a summary: each undo takes one back.
	if err := errors.Join(sum(runtime.CompactFrom, 4), sum(runtime.CompactUpTo, 4)); err != nil {
		t.Fatal(err)
	}
	check("up to the first summary", "SUMMARY|SUMMARY")
	if strings.Contains(asked, "answer three") || !strings.Contains(asked, "answer two") {
		t.Errorf("asked about %.300s", asked)
	}
	if at, err := runtime.SummarizedAt(tr); err != nil || at.IsZero() {
		t.Errorf("nothing to undo: %v", err)
	}
	if err := sum(runtime.CompactFrom, 0); err != nil {
		t.Fatal(err)
	}
	check("all of it", "SUMMARY")
	for _, want := range []string{"SUMMARY|SUMMARY", "one|answer one|two|answer two|SUMMARY", all + "|four"} {
		if err := runtime.UndoSummary(tr); err != nil {
			t.Fatal(err)
		}
		check("undo", want)
	}
	if err := runtime.UndoSummary(tr); !errors.Is(err, runtime.ErrNoSummary) {
		t.Errorf("nothing left to undo: %v", err)
	}
	if err := sum(runtime.CompactUpTo, 0); !errors.Is(err, runtime.ErrNothingToCompact) {
		t.Errorf("up to the first: %v", err)
	}
}
