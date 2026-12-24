package runtime_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The style a conversation starts with is in its system prompt. Another one
// comes with the next prompt, once, and what was sent before stays as it was,
// so that the provider's cache holds. A rewind or a compaction that takes the
// notice away has it given again.
func TestOutputStyleOfAConversation(t *testing.T) {
	t.Parallel()
	first := newTestRun(t)
	turn := func(style *core.OutputStyle) model.Request {
		t.Helper()
		run := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}))
		run.cfg.Workspace, run.cfg.TranscriptPath, run.cfg.OutputStyle = first.workdir, first.cfg.TranscriptPath, style
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		return run.script.requests[0]
	}
	last := func(r model.Request) string { return r.Messages[len(r.Messages)-1].Content }
	plain, terse := &core.OutputStyle{}, &core.OutputStyle{Name: "Terse", Prompt: "BE-TERSE\n", KeepCoding: true}
	poet := &core.OutputStyle{Name: "Poet", Prompt: "IN-VERSE\n"}
	const doing = "## Doing tasks"

	a := turn(poet)
	if !strings.Contains(a.System, "IN-VERSE") || strings.Contains(a.System, doing) || !strings.Contains(a.System, "## Executing actions with care") {
		t.Errorf("the first style is not in the system prompt as it should be:\n%s", a.System)
	}
	if strings.Contains(last(a), "IN-VERSE") {
		t.Error("and given twice")
	}
	same := func(name string, r model.Request, before model.Request) {
		t.Helper()
		if r.System != a.System {
			t.Errorf("%s: the system prompt changed", name)
		}
		for i := range before.Messages {
			x, _ := json.Marshal(before.Messages[i])
			y, _ := json.Marshal(r.Messages[i])
			if string(x) != string(y) {
				t.Errorf("%s: message %d changed:\n%s\n%s", name, i, x, y)
			}
		}
	}
	b := turn(poet)
	same("no change", b, a)
	if strings.Contains(last(b), "output style") {
		t.Errorf("a notice without a change: %s", last(b))
	}
	c := turn(terse)
	same("another style", c, b)
	if !strings.Contains(last(c), "BE-TERSE") || !strings.Contains(last(c), doing) || !strings.HasSuffix(last(c), "do the thing") {
		t.Errorf("the notice: %s", last(c))
	}
	d := turn(terse)
	same("the same again", d, c)
	if strings.Contains(last(d), "BE-TERSE") {
		t.Error("the notice came twice")
	}
	if e := turn(nil); strings.Contains(last(e), "output style") {
		t.Errorf("a run that leaves the style alone: %s", last(e))
	}
	f := turn(plain)
	same("back to the default", f, d)
	if !strings.Contains(last(f), "no longer apply") || !strings.Contains(last(f), doing) {
		t.Errorf("%s", last(f))
	}

	// What a person sees of the prompt is what they typed.
	data, err := os.ReadFile(first.cfg.TranscriptPath)
	if err != nil || !strings.Contains(string(data), `"text": "do the thing"`) {
		t.Errorf("the prompt is not kept as it was typed: %v", err)
	}

	// Rewound to before the last two notices.
	tr, err := new(runtime.Unsaved).Open(first.cfg.TranscriptPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := tr.Replace(tr.Entries()[:4]); err != nil {
		t.Fatal(err)
	}
	if g := turn(terse); !strings.Contains(last(g), "BE-TERSE") {
		t.Errorf("after a rewind the notice is missing: %s", last(g))
	}

	// An old conversation, from before there were styles.
	if err := os.Remove(filepath.Join(filepath.Dir(first.cfg.TranscriptPath), "output-style.json")); err != nil {
		t.Fatal(err)
	}
	if err := tr.Replace(tr.Entries()[:2]); err != nil {
		t.Fatal(err)
	}
	if h := turn(poet); strings.Contains(h.System, "IN-VERSE") || !strings.Contains(last(h), "IN-VERSE") || !strings.Contains(last(h), `"Doing tasks" of the system prompt does not apply`) {
		t.Errorf("%s", last(h))
	}
}

// A compaction starts the cache anew, so the system prompt takes the style.
func TestOutputStyleAfterCompaction(t *testing.T) {
	t.Parallel()
	first := newTestRun(t, textTurn(strings.Repeat("long ", 9000), model.Usage{InputTokens: 10, OutputTokens: 2}))
	if _, err := first.engine.Run(context.Background(), first.cfg); err != nil {
		t.Fatal(err)
	}
	run := newTestRun(t, textTurn("<summary>short</summary>", model.Usage{InputTokens: 10}), textTurn("ok", model.Usage{InputTokens: 10}))
	run.cfg.Workspace, run.cfg.TranscriptPath, run.cfg.AutoCompactTokens = first.workdir, first.cfg.TranscriptPath, 5000
	run.cfg.OutputStyle = &core.OutputStyle{Name: "Terse", Prompt: "BE-TERSE\n", KeepCoding: true}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	reqs := run.script.requests
	if r := reqs[len(reqs)-1]; len(reqs) != 2 || strings.Count(r.System, "BE-TERSE") != 1 {
		t.Errorf("%d requests, the last system prompt:\n%s", len(reqs), r.System)
	}
}
