package runtime_test

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// S57-6: what stays after the summary.
func TestCompactKeepsRecentMessages(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	entry := func(role, content, result string, calls ...string) runtime.TranscriptEntry {
		at = at.Add(time.Second)
		e := runtime.TranscriptEntry{Role: role, Content: content, ToolCallID: result, Timestamp: at}
		for _, id := range calls {
			e.ToolCalls = append(e.ToolCalls, model.ToolCall{ID: id, Name: "bash", Arguments: "{}"})
		}
		if role == model.RoleAssistant {
			e.Reasoning = &model.Reasoning{Text: "thought", Provider: "p", Model: "m"}
		}
		return e
	}
	user, asst, tool := model.RoleUser, model.RoleAssistant, model.RoleTool
	old := entry(user, strings.Repeat("old ", 5000), "")
	big := strings.Repeat("x", 4000) // about 1000 tokens
	for name, c := range map[string]struct {
		entries         []runtime.TranscriptEntry
		keep, threshold int
		want            int // entries kept
	}{
		"off":                       {[]runtime.TranscriptEntry{entry(asst, "a", ""), entry(user, "b", "")}, 0, 0, 0},
		"all that fits":             {[]runtime.TranscriptEntry{entry(asst, "a", ""), entry(user, "b", "")}, 1000, 0, 2},
		"parallel calls":            {[]runtime.TranscriptEntry{entry(asst, big, "", "1", "2"), entry(tool, "r1", "1"), entry(tool, "r2", "2"), entry(user, "next", "")}, 500, 0, 1},
		"parallel calls, all fit":   {[]runtime.TranscriptEntry{entry(asst, "a", "", "1", "2"), entry(tool, "r1", "1"), entry(tool, "r2", "2")}, 1000, 0, 3},
		"oversized last group":      {[]runtime.TranscriptEntry{entry(asst, "a", "", "1", "2"), entry(tool, big, "1"), entry(tool, "r2", "2")}, 500, 0, 0},
		"note between call, result": {[]runtime.TranscriptEntry{entry(asst, big, "", "1"), entry(user, "note", ""), entry(tool, "r1", "1"), entry(asst, "b", "")}, 500, 0, 1},
		"half the threshold":        {[]runtime.TranscriptEntry{entry(user, big, ""), entry(asst, big, ""), entry(user, "b", "")}, 100_000, 3000, 2},
	} {
		tr := runtime.NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
		if err := tr.Replace(append([]runtime.TranscriptEntry{old}, c.entries...)); err != nil {
			t.Fatal(err)
		}
		p := &fakeProvider{turns: []*model.Response{textTurn(summaryReply, model.Usage{})}}
		res, err := runtime.CompactWith(context.Background(), p.Complete, "m", tr, runtime.CompactOptions{
			Trigger: runtime.CompactManual, KeepTokens: c.keep, AutoCompactTokens: c.threshold,
		})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		saved := runtime.NewTranscript(tr.Path())
		if err := saved.Load(); err != nil {
			t.Fatal(err)
		}
		got := saved.Entries()
		want := c.entries[len(c.entries)-c.want:]
		if res.KeptEntries != c.want || len(got) != c.want+1 || !strings.Contains(got[0].Content, "halfway") ||
			(c.want > 0 && !reflect.DeepEqual(got[1:], want)) {
			t.Errorf("%s: kept %d, want %d: %+v", name, res.KeptEntries, c.want, got[1:])
		}
		if said := strings.Contains(p.requests[0].Messages[0].Content, "word for word"); said != (c.want > 0) {
			t.Errorf("%s: the prompt mentions kept messages: %v", name, said)
		}
	}
}

// Nothing is older than the kept messages: no model call is made.
func TestCompactKeepingEverything(t *testing.T) {
	t.Parallel()
	tr := runtime.NewTranscript("")
	tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: "hi"})
	p := &fakeProvider{}
	_, err := runtime.CompactWith(context.Background(), p.Complete, "m", tr, runtime.CompactOptions{Trigger: runtime.CompactManual, KeepTokens: 1000})
	if err != runtime.ErrNothingToCompact || len(p.requests) != 0 || tr.Len() != 1 {
		t.Fatalf("%v, %d requests", err, len(p.requests))
	}
}

// S57-7: the turn context is given once after a compaction, even when every
// entry has the same time.
func TestTurnContextAfterKeptMessages(t *testing.T) {
	t.Parallel()
	run := warmRun(t,
		used(toolTurn(call("t1", "todo_write", map[string]any{"todos": []map[string]any{
			{"content": "Fix the bug", "status": "pending", "activeForm": "Fixing"}}})), 500, 1),
		used(toolTurn(call("c2", "bash", map[string]any{"command": "true"})), 5000, 1),
		textTurn(summaryReply, model.Usage{}),
		textTurn("done", model.Usage{}))
	run.script.turns[0].Usage.InputTokens = 500 // below the threshold
	run.cfg.Execution.MaxRuntimeSec = 0
	at := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	run.cfg.Clock = func() time.Time { return at }
	run.cfg.CompactKeepTokens = 450
	mustRun(t, run)
	reqs := run.script.requests
	if len(reqs) != 5 || !isWarm(reqs[3]) {
		t.Fatalf("%d requests", len(reqs))
	}
	msgs := reqs[4].Messages
	if len(msgs) < 3 {
		t.Fatalf("nothing kept: %+v", msgs)
	}
	for i, m := range msgs {
		if (m.Reminder != "") != (i == len(msgs)-1) {
			t.Errorf("message %d of %d has reminder %q", i, len(msgs), m.Reminder)
		}
	}
	if !strings.Contains(msgs[len(msgs)-1].Reminder, "Fix the bug") {
		t.Errorf("reminder %q", msgs[len(msgs)-1].Reminder)
	}
}
