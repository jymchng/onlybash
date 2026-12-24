package runtime_test

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// The model gets notes with a prompt; the saved entry says what a person saw.
func TestShownPrompt(t *testing.T) {
	const plan, notice = "Plan mode is on", "<task-notification>\nBuild is red\nsee the log\n</task-notification>"
	row := core.Notice{Text: "Build is red", Detail: "see the log"}
	for _, c := range []struct {
		name, prompt       string
		plan, notice, hook bool
		mentions           []string
		sent               []string // what the model gets too
		want               *core.Shown
	}{
		{name: "nothing added", prompt: "why?"},
		{name: "plan", prompt: "why?", plan: true, sent: []string{plan}, want: &core.Shown{Text: "why?"}},
		{name: "plan and a skill", prompt: "/deploy  to b", plan: true, sent: []string{plan, "Deploy to b carefully"}, want: &core.Shown{Text: "/deploy  to b"}},
		{name: "a notice", prompt: "why?", notice: true, sent: []string{notice}, want: &core.Shown{Text: "why?", Notices: []core.Notice{row}}},
		{name: "a wake", prompt: core.WakeShellInput, notice: true, sent: []string{notice}, want: &core.Shown{Notices: []core.Notice{row}}},
		{name: "a hook", prompt: "why?", hook: true, sent: []string{"HOOKED"}, want: &core.Shown{Text: "why?"}},
		{name: "an unknown command", prompt: "/nothing here", sent: []string{"is not a command or skill"}, want: &core.Shown{Text: "/nothing here"}},
		{name: "all, with a file", prompt: "/deploy @a.txt", plan: true, notice: true, hook: true, mentions: []string{"a.txt"},
			sent: []string{plan, notice, "HOOKED", "alpha"}, want: &core.Shown{Text: "/deploy @a.txt", Files: []string{"Read a.txt (1 line)"}, Notices: []core.Notice{row}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tr := newMentionRun(t)
			put(t, filepath.Join(tr.workdir, "a.txt"), "alpha\n")
			tr.cfg.Skills, tr.cfg.Prompt, tr.cfg.Shells = testSkills(t), c.prompt, runtime.NewShells()
			if c.plan {
				tr.cfg.Execution.PermissionMode = core.PermPlan
			}
			if c.notice {
				tr.cfg.Shells.Notify(tr.cfg.Session.ID, "Build is red\nsee the log")
			}
			if c.hook {
				tr.cfg.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{
					hooks.UserPromptSubmit: says(hooks.Outcome{Context: []string{"HOOKED"}}),
				}}
			}
			mentionRun(t, tr, c.mentions...)
			got := savedUser(t, tr)
			if fmt.Sprintf("%+v", deref(got.Shown)) != fmt.Sprintf("%+v", deref(c.want)) || (got.Shown == nil) != (c.want == nil) {
				t.Errorf("shown %+v, want %+v", got.Shown, c.want)
			}
			for _, s := range c.sent {
				if !strings.Contains(got.Content, s) {
					t.Errorf("the model did not get %q: %q", s, got.Content)
				}
			}
		})
	}
}

func deref(s *core.Shown) core.Shown {
	if s == nil {
		return core.Shown{}
	}
	return *s
}

func savedUser(t *testing.T, tr *testRun) (last runtime.TranscriptEntry) {
	t.Helper()
	saved := runtime.NewTranscript(tr.cfg.TranscriptPath)
	if err := saved.Load(); err != nil {
		t.Fatal(err)
	}
	for _, e := range saved.Entries() {
		if e.Role == model.RoleUser {
			last = e
		}
	}
	return last
}

// A message typed during a turn is shown as typed.
func TestShownMessageDuringATurn(t *testing.T) {
	tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": "echo one"})), textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}))
	shells := runtime.NewShells()
	tr.cfg.Shells = shells
	tr.script.onCall = func(n int) {
		if len(tr.script.requests) > 1 {
			return
		}
		for _, s := range []string{"one", "two"} {
			shells.PostUserMessage("ses_test", runtime.UserMessage{ID: s + fmt.Sprint(n), Text: s})
		}
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if e := savedUser(t, tr); deref(e.Shown).Text != "one\n\ntwo" || !strings.Contains(e.Content, "while you were working") {
		t.Errorf("%+v", e)
	}
}

// Entries of older versions are read as they are.
func TestOldEntriesAreRead(t *testing.T) {
	marks := skills.CommandMarks("greet", "all")
	block := skills.MentionsOpen + "Read a.txt (1 line)\n\nalpha" + skills.MentionsClose
	num := func(n int) *int { return &n }
	for name, c := range map[string]struct {
		e    runtime.TranscriptEntry
		want core.Shown
	}{
		"v0.8.166, no number":     {runtime.TranscriptEntry{Content: marks + "Do it" + block}, core.Shown{Text: "/greet all", Files: []string{"Read a.txt (1 line)"}}},
		"v0.8.167, mention_bytes": {runtime.TranscriptEntry{Content: "why?" + block, MentionBytes: num(len(block))}, core.Shown{Text: "why?", Files: []string{"Read a.txt (1 line)"}}},
		"v0.8.167, pasted":        {runtime.TranscriptEntry{Content: "why?" + block, MentionBytes: num(0)}, core.Shown{Text: "why?" + block}},
		"command_bytes":           {runtime.TranscriptEntry{Content: marks + "Do it", MentionBytes: num(0), CommandBytes: num(len(marks))}, core.Shown{Text: "/greet all"}},
		"command_bytes, pasted":   {runtime.TranscriptEntry{Content: marks + "Do it", CommandBytes: num(0)}, core.Shown{Text: marks + "Do it"}},
	} {
		if got := skills.ShownOf(c.e.Content, c.e.Shown, c.e.MentionBytes, c.e.CommandBytes); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
