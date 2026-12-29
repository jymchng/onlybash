package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

func answer(text string, calls ...model.ToolCall) *model.Response {
	return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: text, ToolCalls: calls}}
}

// Card #393: a run does not use a model that the settings do not allow, be it
// named with --model or the default; that is said once in a conversation.
func TestModelNotAllowedIsReplaced(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]int{} // the title is a request of its own
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		asked[req.Model]++
		return answer("ok"), nil
	})
	only := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(asked) == 1 && asked["small-1"] > 0
	}
	writeSettings(t, config.Home(), `{"availableModels":["small-1","big-*"]}`)
	first := waitTask(t, w.srv, w.mustSubmit("", "hi", nil))
	if first.State != core.TaskCompleted || !only() || eventCount(t, w.srv, first.ID, "model.fallback") != 1 {
		t.Fatalf("%s %q, asked %v", first.State, first.Error, asked)
	}
	second := waitTask(t, w.srv, w.mustSubmit(first.SessionID, "again", nil))
	if second.State != core.TaskCompleted || !only() || eventCount(t, w.srv, second.ID, "model.fallback") != 0 {
		t.Fatalf("%s %q, asked %v", second.State, second.Error, asked)
	}
	// With nothing to use instead, the turn says so and asks no model.
	writeSettings(t, config.Home(), `{"availableModels":["big-*"]}`)
	third := waitTask(t, w.srv, w.mustSubmit(first.SessionID, "again", nil))
	if third.State != core.TaskFailed || !strings.Contains(third.Error, "do not allow the model small-1") || !only() {
		t.Fatalf("%s %q, asked %v", third.State, third.Error, asked)
	}
}

// A skill's disallowed-tools holds from its use to the end of the turn,
// whoever used it.
func TestSkillDisallowedTools(t *testing.T) {
	for _, typed := range []bool{true, false} {
		var results []string
		step := 0
		w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
			if last := req.Messages[len(req.Messages)-1]; last.Role == model.RoleTool {
				results = append(results, last.Content)
			}
			step++
			script := []*model.Response{
				answer("", model.ToolCall{ID: "a", Name: "skill", Arguments: `{"name":"locked"}`}),
				answer("", model.ToolCall{ID: "b", Name: "bash", Arguments: `{"command":"echo ran"}`}),
				answer("done"),
				answer("", model.ToolCall{ID: "c", Name: "bash", Arguments: `{"command":"echo ran"}`}),
				answer("done"),
			}
			if typed {
				script = script[1:]
			}
			return script[step-1], nil
		})
		dir := filepath.Join(config.Home(), "skills", "locked")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: locked\ndescription: d\ndisallowed-tools: Bash, WebSearch\n---\nThink.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		prompt := "use it"
		if typed {
			prompt = "/locked"
		}
		first := waitTask(t, w.srv, w.mustSubmit("", prompt, nil))
		if n := len(results); first.State != core.TaskCompleted || n == 0 || !strings.Contains(results[n-1], "the skill locked") || strings.Contains(results[n-1], `"ran`) {
			t.Fatalf("typed %t: %s %q %q", typed, first.State, first.Error, results)
		}
		waitTask(t, w.srv, w.mustSubmit(first.SessionID, "next", nil))
		if last := results[len(results)-1]; !strings.Contains(last, "ran") {
			t.Fatalf("typed %t: the next turn has it back: %s", typed, last)
		}
	}
}

func TestDisableBundledSkills(t *testing.T) {
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return answer("ok"), nil })
	names := func() (out []string) {
		found, _ := w.srv.ext.skills("", nil, nil)
		for _, s := range found {
			out = append(out, s.Name)
		}
		return out
	}
	if !slices.Contains(names(), "code-review") {
		t.Fatal(names())
	}
	writeSettings(t, config.Home(), `{"disableBundledSkills":true}`)
	if len(names()) != 0 {
		t.Error(names())
	}
}

// Card #488: where there is no sandbox and the hosts are closed, wherever that is
// said, no run starts that could reach them all.
func TestClosedHostsWhereThereIsNoSandbox(t *testing.T) {
	const enabled, strict, only = `{"sandbox":{"enabled":true}}`, `{"sandbox":{"network":{"strictAllowlist":true}}}`, `{"sandbox":{"network":{"allowManagedDomainsOnly":true}}}`
	for name, c := range map[string]struct {
		user, managed, flag string
		runs                bool
	}{
		"open":                       {user: enabled, managed: `{}`, runs: true},
		"user, managed strict":       {user: enabled, managed: strict},
		"user, managed only":         {user: enabled, managed: only},
		"managed, user strict":       {user: strict, managed: enabled},
		"--settings, user strict":    {user: strict, managed: `{}`, flag: enabled},
		"--settings, managed only":   {user: `{}`, managed: only, flag: enabled},
		"user, --settings strict":    {user: enabled, managed: `{}`, flag: strict},
		"--settings alone, all open": {user: `{}`, managed: `{}`, flag: enabled, runs: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return answer("ok"), nil })
			t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "managed.json"))
			writeSettings(t, config.Home(), c.user)
			if err := os.WriteFile(config.ManagedSettingsPath(), []byte(c.managed), 0o600); err != nil {
				t.Fatal(err)
			}
			var meta map[string]string
			if c.flag != "" {
				s, err := config.ParseSettingsArg(c.flag)
				if err != nil {
					t.Fatal(err)
				}
				raw, err := s.TaskFlag()
				if err != nil {
					t.Fatal(err)
				}
				meta = map[string]string{flagKey: raw}
			}
			if got := waitTask(t, w.srv, w.mustSubmit("", "hi", meta)); (got.State == core.TaskCompleted) != c.runs {
				t.Errorf("%s %q", got.State, got.Error)
			}
		})
	}
}

// Where there is no sandbox, Claude Code's sandbox.enabled lets commands run,
// failIfUnavailable and this sandbox's own mode do not.
func TestSandboxEnabledWhereThereIsNone(t *testing.T) {
	for settings, runs := range map[string]bool{
		`{"sandbox":{"enabled":true}}`:                          true,
		`{"sandbox":{"enabled":true,"failIfUnavailable":true}}`: false,
		`{"sandbox":{"mode":"workspace-write"}}`:                false,
	} {
		w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return answer("ok"), nil })
		writeSettings(t, config.Home(), settings)
		id := w.mustSubmit("", "hi", nil)
		if got := waitTask(t, w.srv, id); (got.State == core.TaskCompleted) != runs {
			t.Errorf("%s: %s %q", settings, got.State, got.Error)
		}
		w.srv.executor.flushEvents(id)
		if evs := taskEvents(t, w.srv, id, "settings.switches_off"); len(evs) == 1 != runs || runs && !strings.Contains(evs[0].Data["message"].(string), "Commands run without the sandbox: ") {
			t.Errorf("%s: the conversation says %v", settings, evs)
		}
	}
}
