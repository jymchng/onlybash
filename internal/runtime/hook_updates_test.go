package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
)

func says1(tr *testRun, event string) (said []string) {
	for _, ev := range tr.events {
		if ev.Type == "hook.finished" && ev.Data["event"] == event && ev.Data["outcome"] == "changed" {
			said = append(said, ev.Data["message"].(string))
		}
	}
	return said
}

// updatedInput of PermissionRequest: the changed command is checked from the
// start, and the person sees what changed.
func TestHookChangesACallItAllows(t *testing.T) {
	to := func(cmd string) hooks.Outcome {
		in, _ := json.Marshal(map[string]string{"command": cmd})
		return hooks.Outcome{Decision: hooks.Allow, Input: in}
	}
	for name, c := range map[string]struct {
		mode  core.PermissionMode
		rules *runtime.PermissionRules
		out   hooks.Outcome
		ran   string
		asked int
	}{
		"changed":     {core.PermManual, nil, to("touch b"), "touch b", 0},
		"the same":    {core.PermManual, nil, to("touch a"), "touch a", 0},
		"deny rule":   {core.PermManual, &runtime.PermissionRules{Deny: []string{"Bash(touch b)"}}, to("touch b"), "", 0},
		"ask rule":    {core.PermManual, &runtime.PermissionRules{Ask: []string{"Bash(touch b)"}}, to("touch b"), "", 1},
		"was asked":   {core.PermManual, &runtime.PermissionRules{Ask: []string{"Bash(touch a)"}}, to("touch b"), "", 1},
		"home folder": {core.PermManual, nil, to("rm -rf ~"), "", 1},
	} {
		asked := 0
		h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PermissionRequest: says(c.out)}}
		result, tr := bashRun(t, "touch a", h, func(cfg *runtime.Config) {
			cfg.Execution.PermissionMode, cfg.Rules = c.mode, c.rules
			cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
				asked++
				return nil, errors.New("nobody")
			}
		})
		cmd := ""
		if n := ran(tr); n > 0 {
			cmd = tr.exec.requests[0].Command
		}
		if cmd != c.ran || asked != c.asked {
			t.Errorf("%s: ran %q, asked %d times: %s", name, cmd, asked, result)
		}
		said := says1(tr, hooks.PermissionRequest)
		if changed := string(c.out.Input) != `{"command":"touch a"}` && name != "was asked"; changed != (len(said) == 1 && strings.Contains(said[0], "changed the call to: ")) {
			t.Errorf("%s: said %q", name, said)
		}
	}
}

type editable struct {
	savedIn
	done *[]string
}

func (e editable) Edit(where, list, rule string, add bool) (string, error) {
	*e.done = append(*e.done, where+" "+list+" "+rule)
	return where, nil
}

// updatedPermissions: a rule for the conversation holds in its next turn too;
// what is not a hook's to change stays as it was, and the person hears of all.
func TestHookChangesThePermissions(t *testing.T) {
	rule := func(tool, content string) []hooks.UpdateRule {
		return []hooks.UpdateRule{{Tool: tool, Content: content}}
	}
	for name, c := range map[string]struct {
		up    hooks.Update
		next  int // how often a person is asked about touch c in the next turn
		runs  bool
		saved string
		mode  core.PermissionMode
		said  string
	}{
		"session":         {hooks.Update{Type: "addRules", Rules: rule("Bash", "touch *"), Behavior: "allow", Destination: "session"}, 0, true, "", "", "allow rules added for this conversation: Bash(touch *)"},
		"deny":            {hooks.Update{Type: "addRules", Rules: rule("Bash", "touch *"), Behavior: "deny", Destination: "session"}, 0, false, "", "", "deny rules added"},
		"own settings":    {hooks.Update{Type: "addRules", Rules: rule("Bash", "touch *"), Behavior: "allow", Destination: "localSettings"}, 0, true, "localSettings allow Bash(touch *)", "", "in localSettings"},
		"shared settings": {hooks.Update{Type: "addRules", Rules: rule("Bash", "touch *"), Behavior: "allow", Destination: "projectSettings"}, 1, false, "", "", "not changed: a hook cannot write the settings that the project shares"},
		"approvals":       {hooks.Update{Type: "addRules", Rules: rule("Bash", "onlybash hooks approve *"), Behavior: "allow", Destination: "session"}, 1, false, "", "", "only you can allow"},
		"no sandbox":      {hooks.Update{Type: "addRules", Rules: rule("BashUnsandboxed", ""), Behavior: "allow", Destination: "session"}, 1, false, "", "", "only you can allow"},
		"deny taken away": {hooks.Update{Type: "removeRules", Rules: rule("Bash", "touch *"), Behavior: "deny", Destination: "userSettings"}, 1, false, "", "", "only you can take deny rules"},
		"not a rule":      {hooks.Update{Type: "addRules", Rules: rule("Bash)", ""), Behavior: "allow", Destination: "session"}, 1, false, "", "", "cannot be read"},
		"mode":            {hooks.Update{Type: "setMode", Mode: "acceptEdits", Destination: "session"}, 0, true, "", core.PermAcceptEdits, "permission mode accept edits"},
		"bypass":          {hooks.Update{Type: "setMode", Mode: "bypassPermissions", Destination: "session"}, 1, false, "", "", "a hook cannot turn on bypass mode"},
		"folder":          {hooks.Update{Type: "addDirectories", Directories: []string{"/"}, Destination: "session"}, 1, false, "", "", "/add-dir"},
		"unknown":         {hooks.Update{Type: "more"}, 1, false, "", "", "is not known"},
	} {
		modes, asked, saved := runtime.NewModes(), 0, []string{}
		set := func(cfg *runtime.Config) {
			cfg.Modes, cfg.Execution.PermissionMode, cfg.Rules = modes, core.PermManual, &runtime.PermissionRules{}
			cfg.RuleStore = editable{savedIn("/p/s.json"), &saved}
			cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
				asked++
				return nil, errors.New("nobody")
			}
		}
		h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PermissionRequest: says(hooks.Outcome{Decision: hooks.Allow, Updates: []hooks.Update{c.up}})}}
		_, tr := bashRun(t, "touch a", h, set)
		if said := says1(tr, hooks.PermissionRequest); ran(tr) != 1 || len(said) != 1 || !strings.Contains(said[0], c.said) {
			t.Errorf("%s: ran %d, said %q", name, ran(tr), said)
		}
		if m, _ := modes.Get(tr.cfg.Session.ID); m != c.mode && !(c.mode == "" && m == core.PermManual) {
			t.Errorf("%s: mode %q", name, m)
		}
		h.on[hooks.PermissionRequest] = says(hooks.Outcome{})
		_, tr = bashRun(t, "touch c", h, func(cfg *runtime.Config) {
			if set(cfg); c.mode != "" {
				cfg.Execution.PermissionMode = "" // the client sends none, and the conversation keeps its own
			}
		})
		if asked != c.next || (ran(tr) == 1) != c.runs || !slices.Equal(saved, strings.FieldsFunc(c.saved, func(r rune) bool { return r == '|' })) {
			t.Errorf("%s: next turn asked %d, ran %d, saved %q", name, asked, ran(tr), saved)
		}
	}
}

func TestPromptHookNamesTheConversation(t *testing.T) {
	name := ""
	tr := newTestRun(t, done())
	tr.cfg.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.UserPromptSubmit: says(hooks.Outcome{Title: "auth"})}}
	tr.cfg.SetTitle = func(s string) { name = s }
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil || name != "auth" {
		t.Errorf("%q %v", name, err)
	}
	if said := says1(tr, hooks.UserPromptSubmit); len(said) != 1 || !strings.Contains(said[0], "auth") {
		t.Errorf("%q", said)
	}
	again := newTestRun(t, done())
	again.cfg.Hooks, again.cfg.SetTitle, again.cfg.Session.Title = tr.cfg.Hooks, tr.cfg.SetTitle, "auth"
	if _, err := again.engine.Run(context.Background(), again.cfg); err != nil || len(says1(again, hooks.UserPromptSubmit)) != 0 {
		t.Errorf("said again: %v", err)
	}
}
