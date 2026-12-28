package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func compactWith(t *testing.T, entries []runtime.TranscriptEntry, opts runtime.CompactOptions, replies ...any) (*runtime.Transcript, []model.Request, error) {
	t.Helper()
	tr := runtime.NewTranscript(filepath.Join(t.TempDir(), "transcript.json"))
	if err := tr.Replace(entries); err != nil {
		t.Fatal(err)
	}
	var asked []model.Request
	_, err := runtime.CompactWith(context.Background(), func(_ context.Context, req model.Request) (*model.Response, error) {
		asked = append(asked, req)
		if len(asked) > len(replies) {
			t.Fatalf("request %d was not expected", len(asked))
		}
		switch r := replies[len(asked)-1].(type) {
		case error:
			return nil, r
		case *model.Response:
			return r, nil
		default:
			return textTurn(r.(string), model.Usage{}), nil
		}
	}, "m", tr, opts)
	return tr, asked, err
}

func cutReply(text string) *model.Response {
	r := textTurn(text, model.Usage{InputTokens: 10, OutputTokens: 20})
	r.StopReason = model.StopMaxTokens
	return r
}

func longTalk() []runtime.TranscriptEntry {
	return []runtime.TranscriptEntry{
		{Role: model.RoleUser, Content: strings.Repeat("long question ", 2000)},
		{Role: model.RoleAssistant, Content: "answer"},
	}
}

// Card #469: a reply that ended at the output limit took the place of the
// conversation without its end, or with nothing but the draft.
func TestSummaryThatWasCutOff(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		replies []any
		want    string // the summary; "" when it fails
		room    []int  // MaxTokens of each request
	}{
		"in the summary, then whole":  {[]any{cutReply("<analysis>x</analysis><summary>1. Req"), "<summary>all of it</summary>"}, "all of it", []int{20000, 20000}},
		"in the draft, then whole":    {[]any{cutReply("<analysis>first the user"), "<summary>all of it</summary>"}, "all of it", []int{20000, 20000}},
		"twice":                       {[]any{cutReply("<summary>1. Req"), cutReply("<summary>1. Request: a, b")}, "1. Request: a, b\n\n[The summary was cut off here", []int{20000, 20000}},
		"twice, the second a draft":   {[]any{cutReply("<summary>1. Req"), cutReply("<analysis>again")}, "1. Req\n\n[The summary was cut off here", []int{20000, 20000}},
		"twice in the draft":          {[]any{cutReply("<analysis>first"), cutReply("<analysis>again")}, "", []int{20000, 20000}},
		"after its end":               {[]any{cutReply("<summary>all of it</summary>\nAnd")}, "all of it", []int{20000}},
		"a model that writes less":    {[]any{fmt.Errorf("max_tokens: 20000 > 4096, which is the maximum allowed: %w", model.ErrInvalidRequest), "<summary>all of it</summary>"}, "all of it", []int{20000, 4096}},
		"too long, and then cut off":  {[]any{tooLong("prompt is too long"), cutReply("<summary>1. Req"), "<summary>all of it</summary>"}, "all of it", []int{20000, 20000, 20000}},
		"the tags are quoted":         {[]any{"<analysis>I write <summary> next, up to </summary>.</analysis>\n\n<summary>The parser reads <summary>x</summary> blocks.\n7. Pending: tests</summary>"}, "The parser reads <summary>x</summary> blocks.\n7. Pending: tests", []int{20000}},
		"a summary without its marks": {[]any{"<analysis>x</analysis>\nall of it"}, "all of it", []int{20000}},
	} {
		tr, asked, err := compactWith(t, longTalk(), runtime.CompactOptions{Trigger: runtime.CompactManual}, c.replies...)
		if (err != nil) != (c.want == "") {
			t.Errorf("%s: %v", name, err)
		}
		if got := tr.Entries()[0].Content; c.want != "" && !strings.Contains(got, "Summary:\n"+c.want) {
			t.Errorf("%s: %q", name, got)
		}
		if c.want == "" && tr.Len() != 2 {
			t.Errorf("%s: the conversation is gone", name)
		}
		for i, req := range asked {
			if req.MaxTokens != c.room[i] {
				t.Errorf("%s: request %d has room for %d, want %d", name, i+1, req.MaxTokens, c.room[i])
			}
			short := i > 0 && len(c.replies) > 0
			if r, ok := c.replies[max(0, i-1)].(*model.Response); short && ok && r.StopReason == model.StopMaxTokens &&
				!strings.Contains(req.Messages[0].Content, "was cut off at the output limit") {
				t.Errorf("%s: request %d does not say why it comes again", name, i+1)
			}
		}
		if len(asked) != len(c.room) {
			t.Errorf("%s: %d requests, want %d", name, len(asked), len(c.room))
		}
	}
}

// A second summary reads the whole of the first: it is all that is left of
// what came before. The plan-mode reminder is nothing the user said.
func TestSummaryOfASummary(t *testing.T) {
	t.Parallel()
	first := "This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\nSummary:\n" +
		strings.Repeat("a", 25_000) + " THE RULE " + strings.Repeat("b", 25_000)
	_, asked, err := compactWith(t, append([]runtime.TranscriptEntry{{Role: model.RoleUser, Content: first}}, longTalk()...),
		runtime.CompactOptions{Trigger: runtime.CompactManual}, summaryReply)
	if err != nil || !strings.Contains(asked[0].Messages[0].Content, "THE RULE") {
		t.Fatalf("%v: the middle of the first summary is not in the request for the second", err)
	}

	run := newTestRun(t, textTurn("a plan", model.Usage{}))
	run.cfg.Execution.PermissionMode = "plan"
	run.cfg.Prompt = strings.Repeat("plan the till ", 300)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	tr := runtime.NewTranscript(run.cfg.TranscriptPath)
	if err := tr.Load(); err != nil || !strings.Contains(tr.Entries()[0].Content, "Plan mode is on") {
		t.Fatalf("the reminder is not in the conversation: %v", err)
	}
	_, asked, err = compactWith(t, tr.Entries(), runtime.CompactOptions{Trigger: runtime.CompactManual}, summaryReply)
	if err != nil || strings.Contains(asked[0].Messages[0].Content, "Plan mode is on") || !strings.Contains(asked[0].Messages[0].Content, "plan the till") {
		t.Fatalf("%v: the summary reads the reminder as the user's words", err)
	}
}

// A prompt that has no answer yet stays word for word when the conversation
// before it is summarised, and the model is not sent back to the old task.
func TestCompactKeepsTheNewPrompt(t *testing.T) {
	t.Parallel()
	talk := func(last string) []runtime.TranscriptEntry {
		return append(longTalk(), runtime.TranscriptEntry{Role: model.RoleUser, Content: last, TaskID: "tsk_1"})
	}
	summed := runtime.TranscriptEntry{Role: model.RoleUser, Content: "This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\n" + strings.Repeat("s", 9000)}
	for name, c := range map[string]struct {
		trigger runtime.CompactTrigger
		entries []runtime.TranscriptEntry
		kept    bool
	}{
		"automatic":            {runtime.CompactAuto, talk("rename x to y"), true},
		"too long":             {runtime.CompactOverflow, talk("rename x to y"), true},
		"by hand":              {runtime.CompactManual, talk("rename x to y"), false},
		"the prompt is large":  {runtime.CompactOverflow, talk(strings.Repeat("log line ", 4000)), false},
		"only the prompt":      {runtime.CompactOverflow, talk(strings.Repeat("log ", 4000))[2:], false},
		"after only a summary": {runtime.CompactOverflow, append([]runtime.TranscriptEntry{summed}, talk("rename x to y")[2]), false},
		"in the middle":        {runtime.CompactAuto, longTalk(), false},
	} {
		tr, asked, err := compactWith(t, c.entries, runtime.CompactOptions{Trigger: c.trigger}, summaryReply)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := tr.Entries()
		if kept := len(got) == 2 && got[1].Content == c.entries[len(c.entries)-1].Content && got[1].TaskID == "tsk_1"; kept != c.kept {
			t.Errorf("%s: kept %v, want %v: %+v", name, kept, c.kept, got)
		}
		if old := strings.Contains(got[0].Content, "Continue with the last task"); old != (!c.kept && c.trigger != runtime.CompactManual) {
			t.Errorf("%s: sent back to the last task: %v", name, old)
		}
		if said := strings.Contains(asked[0].Messages[0].Content, "word for word; do not repeat it"); said != c.kept {
			t.Errorf("%s: the summary is told that the message stays: %v", name, said)
		}
	}
}

// Claude Code's section "Compact instructions" of CLAUDE.md.
func TestCompactInstructionsOfTheProject(t *testing.T) {
	t.Parallel()
	files := []memory.Loaded{
		{Text: "# Project\nUse tabs.\n\n## Compact Instructions\n\nKeep every ticket number.\n\n### More\nAnd the port.\n\n```\n# no heading\n```\n\n## Tests\nRun make.\n"},
		{Text: "# compact instructions\nNot loaded.\n", Why: "too large"},
		{Text: "# Summary instructions for authors\nNo.\n"},
	}
	_, asked, err := compactWith(t, longTalk(), runtime.CompactOptions{Trigger: runtime.CompactAuto, Memory: files}, summaryReply)
	if err != nil {
		t.Fatal(err)
	}
	ask := asked[0].Messages[0].Content
	for _, want := range []string{"instruction files say about summaries", "Keep every ticket number.", "And the port.", "# no heading"} {
		if !strings.Contains(ask, want) {
			t.Errorf("%q is not in the request", want)
		}
	}
	for _, no := range []string{"Use tabs", "Run make", "Not loaded", "No.\n"} {
		if strings.Contains(ask, no) {
			t.Errorf("%q is in the request", no)
		}
	}
	if _, asked, _ = compactWith(t, longTalk(), runtime.CompactOptions{Trigger: runtime.CompactAuto, Memory: files[1:]}, errors.New("x")); strings.Contains(asked[0].Messages[0].Content, "instruction files") {
		t.Error("files without the section are named")
	}
}

// GitHub issue #48: a stand-in that refuses above a size. The main model is not
// available, the fallback model reads less, and the prompt survives whole.
func TestTooLongForTheFallbackModel(t *testing.T) {
	t.Parallel()
	for name, room := range map[string]int{"once": 20_000, "never enough": 10} {
		var sizes []int
		run, p := resilient(t, "small", func(_ int, req model.Request) (*model.Response, error) {
			size := 0
			for _, m := range req.Messages {
				size += len(m.Content)
			}
			switch {
			case req.Model == "big":
				return nil, down
			case isText(req):
				return textTurn(summaryReply, model.Usage{}), nil
			case size > room:
				return nil, tooLong(fmt.Sprintf("prompt is too long: %d > %d", size, room))
			}
			sizes = append(sizes, size)
			return textTurn("done", model.Usage{}), nil
		})
		run.cfg.Prompt = "rename x to y, and keep MARIGOLD-7"
		tr := runtime.NewTranscript(run.cfg.TranscriptPath)
		if err := tr.Replace(longTalk()); err != nil {
			t.Fatal(err)
		}
		_, err := run.engine.Run(context.Background(), run.cfg)
		if got := strings.Join(p.seen, ","); got != "big,small,small compacts,small" {
			t.Errorf("%s: asked %s", name, got)
		}
		if name != "once" {
			if err == nil || !strings.Contains(err.Error(), "too long for small after it was summarised") {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err != nil || len(sizes) != 1 {
			t.Fatalf("%s: %v", name, err)
		}
		if err := tr.Load(); err != nil || tr.Len() != 3 || !strings.HasPrefix(tr.Entries()[1].Content, run.cfg.Prompt) {
			t.Errorf("%s: %v, %d entries; the prompt is not there word for word", name, err, tr.Len())
		}
	}
}
