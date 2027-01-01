package runtime_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func talk(n int) []runtime.TranscriptEntry {
	return []runtime.TranscriptEntry{{Role: model.RoleUser, Content: strings.Repeat("question ", n/9)}, {Role: model.RoleAssistant, Content: "done"}}
}

// usedSkill is a skill that the model loaded, with size bytes of rules.
func usedSkill(name string, size int) []runtime.TranscriptEntry {
	text := "RULES OF " + name + " " + strings.Repeat("r", size) + " END OF " + name
	return []runtime.TranscriptEntry{callOf("c"+name, "skill", map[string]any{"name": name}),
		resultOf("c"+name, "skill", map[string]any{"ok": true, "name": name, "dir": "/skills/" + name, "instructions": text})}
}

func joined(lists ...[]runtime.TranscriptEntry) (all []runtime.TranscriptEntry) {
	for _, l := range lists {
		all = append(all, l...)
	}
	return all
}

// Card #541: /compact soon after /kanban-relentless threw its instructions
// away, as they were more than a quarter of the conversation, and told the
// summarizer that they stay.
func TestTheSkillJustUsedStays(t *testing.T) {
	t.Parallel()
	typed := runtime.TranscriptEntry{Role: model.RoleUser, Content: "<command-name>/board</command-name>\n<command-args>x</command-args>\n" +
		"The user invoked the \"board\" skill (directory: /skills/board). It is loaded, do not load it again. Its instructions:\n\nRULES OF board " + strings.Repeat("r", 15_000) + " END OF board"}
	for name, entries := range map[string][]runtime.TranscriptEntry{
		"typed":               joined([]runtime.TranscriptEntry{typed}, talk(6000)),
		"loaded by the model": joined(usedSkill("board", 15_000), talk(6000)),
		"older ones before":   joined(usedSkill("one", 15_000), usedSkill("two", 15_000), usedSkill("board", 15_000), talk(6000)),
	} {
		for _, trigger := range []runtime.CompactTrigger{runtime.CompactManual, runtime.CompactAuto} {
			tr, asked, err := compactWith(t, entries, runtime.CompactOptions{Trigger: trigger}, summaryReply)
			if err != nil {
				t.Errorf("%s, %s: %v", name, trigger, err)
				continue
			}
			got, ask := tr.Entries()[0].Content, asked[0].Messages[0].Content
			if !strings.Contains(got, "RULES OF board") || !strings.Contains(got, `<used-skill name="board" folder="/skills/board">`) {
				t.Errorf("%s, %s: the skill is gone:\n%.600s", name, trigger, got)
			}
			if whole := strings.Contains(got, "END OF board"); trigger == runtime.CompactManual && !whole {
				t.Errorf("%s: not whole", name)
			}
			if !strings.Contains(ask, "board") || !strings.Contains(ask, "word for word") {
				t.Errorf("%s, %s: the summarizer does not know what stays", name, trigger)
			}
		}
	}
}

// Claude Code's sizes: 5,000 tokens of each, 25,000 of all, the newest first.
// What is cut or left out is named, also after the next summary, and the
// summarizer hears of it.
func TestSkillsThatHaveNoRoomAreNamed(t *testing.T) {
	t.Parallel()
	entries := usedSkill("long", 40_000)
	for i := range 6 {
		entries = append(entries, usedSkill(fmt.Sprint("s", i), 18_000)...)
	}
	entries = joined(usedSkill("first", 18_000), entries, talk(300_000))
	tr, asked, err := compactWith(t, entries, runtime.CompactOptions{Trigger: runtime.CompactManual}, summaryReply)
	if err != nil {
		t.Fatal(err)
	}
	got, ask := tr.Entries()[0].Content, asked[0].Messages[0].Content
	for i := 1; i < 6; i++ {
		if !strings.Contains(got, fmt.Sprint("END OF s", i)) {
			t.Errorf("s%d is not whole", i)
		}
	}
	left := "Load one again with the skill tool before you go on with its work:\n- first (folder: /skills/first)\n- long (folder: /skills/long)\n- s0 (folder: /skills/s0)"
	if !strings.Contains(got, left) || strings.Contains(got, "RULES OF long") {
		t.Errorf("what was left out is not named: %s", got[len(got)-500:])
	}
	if !strings.Contains(ask, "do not stay: first, long, s0") {
		t.Error("the summarizer does not hear what goes")
	}
	// Once more: what was left out is still named, and one used again is not.
	tr, asked, err = compactWith(t, joined(tr.Entries(), usedSkill("first", 100), talk(300_000)), runtime.CompactOptions{Trigger: runtime.CompactManual}, summaryReply)
	if err != nil {
		t.Fatal(err)
	}
	got = tr.Entries()[0].Content
	if !strings.Contains(got, "- long (folder: /skills/long)\n- s0") || strings.Contains(got, "- first") || !strings.Contains(got, "END OF first") || strings.Count(got, "- s0 ") != 1 {
		t.Errorf("after the second summary: %s", got[len(got)-500:])
	}
	if strings.Contains(asked[0].Messages[0].Content, "- s0 (folder") {
		t.Error("the second summary reads the names, which are said anew")
	}

	tr, asked, err = compactWith(t, joined(usedSkill("long", 40_000), talk(90_000)), runtime.CompactOptions{Trigger: runtime.CompactManual}, summaryReply)
	if err != nil {
		t.Fatal(err)
	}
	got = tr.Entries()[0].Content
	if !strings.Contains(got, "RULES OF long") || strings.Contains(got, "END OF long") || !strings.Contains(got, `[cut here. Load "long" again with the skill tool to read the rest; its folder is /skills/long]`) {
		t.Errorf("a cut skill does not say how to get the rest: %s", got[len(got)-400:])
	}
	if !strings.Contains(asked[0].Messages[0].Content, "Only the beginning stays of: long") {
		t.Error("the summarizer does not hear what is cut")
	}
}

// A typed skill that is cut does not say any more that it must not be loaded.
func TestACutSkillMayBeLoadedAgain(t *testing.T) {
	t.Parallel()
	typed := runtime.TranscriptEntry{Role: model.RoleUser, Content: "<command-name>/board</command-name>\n" +
		"The user invoked the \"board\" skill (directory: /my skills/board (new)). It is loaded, do not load it again. Its instructions:\n\nRULES " + strings.Repeat("r", 30_000)}
	entries := joined([]runtime.TranscriptEntry{typed}, talk(90_000))
	for range 2 {
		tr, _, err := compactWith(t, entries, runtime.CompactOptions{Trigger: runtime.CompactManual}, summaryReply)
		if err != nil {
			t.Fatal(err)
		}
		got := tr.Entries()[0].Content
		if strings.Contains(got, "It is loaded, do not load it again") || strings.Count(got, "its folder is /my skills/board (new)]") != 1 {
			t.Errorf("%.700s\n…\n%s", got, got[len(got)-300:])
		}
		entries = joined(tr.Entries(), talk(90_000))
	}
}

// A conversation that is little more than its skill stays as it is, and the
// error says what takes the room.
func TestACompactionThatCannotHelpKeepsTheSkill(t *testing.T) {
	t.Parallel()
	entries := joined(usedSkill("board", 15_000), []runtime.TranscriptEntry{{Role: model.RoleAssistant, Content: "ok"}})
	// No request is made for it (compactWith fails at one without an answer).
	tr, _, err := compactWith(t, entries, runtime.CompactOptions{Trigger: runtime.CompactManual})
	if !errors.Is(err, runtime.ErrNotSmaller) || !strings.Contains(err.Error(), "skill board") {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(tr.Entries()[1].Content, "END OF board") {
		t.Error("the skill is gone")
	}
	// Here only the summary shows it.
	entries = joined(usedSkill("board", 15_000), talk(4000))
	_, _, err = compactWith(t, entries, runtime.CompactOptions{Trigger: runtime.CompactManual}, "<summary>"+strings.Repeat("long ", 1000)+"</summary>")
	if !errors.Is(err, runtime.ErrNotSmaller) || !strings.Contains(err.Error(), "skill board") {
		t.Errorf("%v", err)
	}
}

// Skills that stay must not fill a small window again, or the next request
// would start the next summary: with a window of this many tokens, a skill and
// a few commands, one summary is enough for several more.
func TestSkillsThatStayDoNotStartTheNextSummary(t *testing.T) {
	t.Parallel()
	for _, window := range []int{6_000, 12_000, 40_000} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "x"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		tr := runtime.NewTranscript(filepath.Join(dir, "transcript.json"))
		var entries []runtime.TranscriptEntry
		for i := range 8 {
			entries = append(entries, usedSkill(fmt.Sprint("s", i), 19_000)...)
		}
		if err := tr.Replace(joined(entries, talk(window*2))); err != nil {
			t.Fatal(err)
		}
		const fixed = 3_000 // tokens of the instructions and tools
		if _, err := runtime.CompactWith(context.Background(), func(context.Context, model.Request) (*model.Response, error) {
			return textTurn(summaryReply, model.Usage{}), nil
		}, "m", tr, runtime.CompactOptions{Trigger: runtime.CompactAuto, AutoCompactTokens: window, FixedTokens: fixed}); err != nil {
			t.Fatal(err)
		}
		if after := runtime.EstimateTokens(tr.Size()) + fixed; after > window*9/10 {
			t.Errorf("window %d: %d tokens right after the summary", window, after)
		}
		if got := tr.Entries()[0].Content; !strings.Contains(got, "RULES OF s7") {
			t.Errorf("window %d: nothing is left of the newest skill", window)
		}
	}
}

// The same in a run, with a provider that counts the whole request: a skill
// loaded in a window this small leads to one summary, not to one for each
// request.
func TestASkillInASmallWindowIsSummarisedOnce(t *testing.T) {
	t.Parallel()
	run := newTestRun(t)
	tr := runtime.NewTranscript(run.cfg.TranscriptPath)
	if err := tr.Replace(joined(usedSkill("one", 19_000), usedSkill("two", 19_000), talk(40_000))); err != nil {
		t.Fatal(err)
	}
	summaries, n := 0, 0
	size := func(req *model.Request) int {
		all := len(req.System)
		for _, m := range req.Messages {
			all += len(m.Content)
		}
		for _, s := range req.Tools {
			all += len(s.Description) + len(fmt.Sprint(s.Parameters))
		}
		return runtime.EstimateTokens(all)
	}
	run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
		if len(req.Tools) == 0 {
			summaries++
			return textTurn(summaryReply, model.Usage{InputTokens: 10, OutputTokens: 10}), nil
		}
		if n++; n > 6 {
			return textTurn("done", model.Usage{InputTokens: int64(size(&req))}), nil
		}
		r := toolTurn(call(fmt.Sprint("c", n), "bash", map[string]any{"command": "true"}))
		r.Usage = model.Usage{InputTokens: int64(size(&req))}
		return r, nil
	})
	run.cfg.AutoCompactTokens = 20_000
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil || summaries != 1 {
		t.Errorf("%d summaries, %v", summaries, err)
	}
}
