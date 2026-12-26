package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/skills"
)

// Card #426: at the prompt of a terminal the first skill and up to five more
// load, each with the text behind them all as its arguments.
func TestStackedSkills(t *testing.T) {
	root := t.TempDir()
	for name, field := range map[string]string{"a": "", "b": "", "c": "", "d": "", "e": "", "f": "", "g": "", "forked": "context: fork\n", "hidden": "user-invocable: false\n"} {
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\n"+field+"---\nBODY "+name+" ($ARGUMENTS)"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	found, problems := skills.Discover([]skills.Root{{Dir: root, Scope: skills.ScopeUser}})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	found = append(skills.WithBundled(found, nil), skills.Skill{Name: "flow", Scope: skills.ScopeUser, UserInvocable: true, Workflow: true})
	typed := map[string]string{"interactive": "true"}
	for name, c := range map[string]struct {
		prompt string
		meta   map[string]string
		loaded string // the skills, a letter for each
		args   string
	}{
		"two":                     {"/a /b 123", typed, "ab", "123"},
		"lines between them":      {"/a\n/b\n\n1  2", typed, "ab", "1  2"},
		"no arguments":            {"/a /b", typed, "ab", ""},
		"six at most":             {"/a /b /c /d /e /f /g x", typed, "abcdef", "/g x"},
		"a word ends it":          {"/a see /b", typed, "a", "see /b"},
		"no such skill":           {"/a /usr/bin /b", typed, "a", "/usr/bin /b"},
		"not for a person":        {"/a /hidden", typed, "a", "/hidden"},
		"one in a subagent":       {"/a /b /forked x", typed, "ab", "/forked x"},
		"a workflow":              {"/a /flow x", typed, "a", "/flow x"},
		"a review":                {"/a /code-review x", typed, "a", "/code-review x"},
		"/loop":                   {"/a /loop /b", typed, "a", "/loop /b"},
		"with -p":                 {"/a /b 123", nil, "a", "/b 123"},
		"a background session":    {"/a /b", map[string]string{"interactive": "true", "unattended": "true"}, "a", "/b"},
		"a message or reminder":   {"/a /b", map[string]string{"interactive": "true", "message_from": "x"}, "a", "/b"},
		"a bundled one, second":   {"/a /verify the menu", typed, "a", "the menu"},
		"a bundled one, at first": {"/verify /a the menu", typed, "a", "the menu"},
	} {
		t.Run(name, func(t *testing.T) {
			tr := newTestRun(t, done())
			tr.cfg.Skills, tr.cfg.Prompt, tr.cfg.Task.Metadata = found, c.prompt, c.meta
			h := oneHook(hooks.UserPromptExpansion, hooks.Outcome{Context: []string{"noted"}})
			tr.cfg.Hooks = h
			var used []string
			tr.cfg.SkillUsed = func(name string) { used = append(used, name) }
			if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
				t.Fatal(err)
			}
			got := lastUser(tr.script.requests[0])
			for _, s := range []string{"a", "b", "c", "d", "e", "f", "g", "forked", "hidden"} {
				if want := strings.Contains(c.loaded, s); strings.Contains(got, "BODY "+s+" ("+c.args+")") != want {
					t.Errorf("%s loaded: %t is wrong in\n%s", s, !want, got)
				}
			}
			if !slices.Equal(used, strings.Split(c.loaded, "")) {
				t.Errorf("used %v", used)
			}
			// What was typed is at the start, as with one skill.
			first, rest := skills.CutCommand(c.prompt)
			if !strings.HasPrefix(got, skills.CommandMarks(first[1:], rest)) {
				t.Errorf("starts with %.120q", got)
			}
			if strings.Contains(got, "Then check the change: the menu.") != strings.Contains(c.prompt, "/verify") {
				t.Errorf("no /verify in\n%s", got)
			}
			var hooked []string // a guard on a skill sees it wherever it stands
			for _, r := range h.reqs {
				if r.Kind != "verify" {
					hooked = append(hooked, r.Kind)
				}
				if r.More["command_args"] != c.args {
					t.Errorf("a hook has the arguments %q", r.More["command_args"])
				}
			}
			if !slices.Equal(hooked, used) || strings.Count(got, "noted") != len(h.reqs) {
				t.Errorf("hooks ran for %v", hooked)
			}
		})
	}

	// A hook that stops the second one stops the message.
	tr := newTestRun(t, done())
	tr.cfg.Skills, tr.cfg.Prompt, tr.cfg.Task.Metadata = found, "/a /b x", typed
	tr.cfg.Hooks = &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.UserPromptExpansion: func(r hooks.Request) hooks.Outcome {
		if r.Kind == "b" {
			return hooks.Outcome{Decision: hooks.Block, Reason: "not b"}
		}
		return hooks.Outcome{}
	}}}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err == nil || !strings.Contains(err.Error(), "not b") || len(tr.script.requests) != 0 {
		t.Errorf("%v, %d requests", err, len(tr.script.requests))
	}
}
