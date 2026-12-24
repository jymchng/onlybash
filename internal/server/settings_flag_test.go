package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// sent is a client's --settings as it reaches the server.
func sent(t *testing.T, text string) string {
	t.Helper()
	s, err := config.ParseSettingsArg(text)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := s.TaskFlag()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func callTurn(tool string, args map[string]any) model.FakeTurn {
	raw, _ := json.Marshal(args)
	return model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "c1", Name: tool, Arguments: string(raw)}}}
}

// results is every tool result the model read.
func (h *hookHarness) results() string {
	var out []string
	for _, req := range h.fake.Requests() {
		for _, m := range req.Messages {
			if m.Role == model.RoleTool {
				out = append(out, m.Content)
			}
		}
	}
	return strings.Join(out, "\n")
}

// The same text means the same in the settings file and in --settings, also
// in the turns after, with --bare and with --setting-sources.
func TestSettingsFlagInASession(t *testing.T) {
	const command = "echo hi > made; echo done"
	for name, c := range map[string]struct {
		settings string
		runs     bool // the command runs and makes the file
		offers   string
	}{
		"nothing":            {`{}`, true, "web_fetch"},
		"deny":               {`{"permissions":{"deny":["Bash(echo *)"]}}`, false, "web_fetch"},
		"ask":                {`{"permissions":{"ask":["Bash(echo *)"]}}`, false, "web_fetch"},
		"no auto mode":       {`{"permissions":{"disableAutoMode":"disable"}}`, false, "web_fetch"},
		"plan mode":          {`{"permissions":{"ask":["Bash"]}}`, false, "web_fetch"},
		"a parameter":        {`{"permissions":{"deny":["Bash(description:make*)"]}}`, false, "web_fetch"},
		"the sandbox":        {`{"sandbox":{"mode":"read-only","allowUnsandboxed":false}}`, false, ""},
		"no web":             {`{"webTools":false}`, true, "-web_fetch"},
		"not in the project": {`{"projectWorkspace":false}`, false, ""},
	} {
		for _, where := range []string{"file", "flag", "flag, bare", "flag, no sources"} {
			t.Run(name+", "+where, func(t *testing.T) {
				turn := callTurn("bash", map[string]any{"command": command, "description": "make it"})
				h := newHookHarness(t, []model.FakeTurn{turn, {Text: "ok"}, turn, {Text: "ok"}})
				md := map[string]string{NoApprovalQueueKey: "true"}
				if where == "file" {
					h.write(config.SettingsPath(), c.settings)
				} else {
					md["settings"] = sent(t, c.settings)
				}
				switch where {
				case "flag, bare":
					md["bare"] = "true"
				case "flag, no sources":
					md["setting_sources"] = "project"
				}
				made := filepath.Join(h.project, "made")
				for turn := range 2 { // the second continues the session
					task := h.turn("ses_spawner", "go", md)
					_, err := os.Stat(made)
					if (err == nil) != c.runs {
						t.Fatalf("turn %d: ran %v, want %v (%s %s)\n%s", turn, err == nil, c.runs, task.State, task.Error, h.results())
					}
					_ = os.Remove(made)
				}
				if reqs := h.fake.Requests(); c.offers != "" && len(reqs) > 0 && where != "flag, bare" {
					tool, off := strings.CutPrefix(c.offers, "-")
					if slices.Contains(offered(reqs[0]), tool) == off {
						t.Errorf("offered %v", offered(reqs[0]))
					}
				}
			})
		}
	}
}

// --settings switches the person's hooks off, not the administrator's.
func TestSettingsFlagHooks(t *testing.T) {
	h := newHookHarness(t, repeatTurns(3, "echo hi"))
	h.settings(h.shared(), "touch "+h.mark, "")
	h.approve()
	ran := func(md map[string]string) bool {
		t.Helper()
		_ = os.Remove(h.mark)
		if task := h.run(h.project, md); task.State != core.TaskCompleted {
			t.Fatal(task.State, task.Error)
		}
		_, err := os.Stat(h.mark)
		return err == nil
	}
	off := map[string]string{"settings": sent(t, `{"disableAllHooks":true}`)}
	if !ran(nil) || ran(off) {
		t.Fatal("disableAllHooks in --settings does not decide")
	}
	if err := os.Remove(h.shared()); err != nil {
		t.Fatal(err)
	}
	h.settings(config.ManagedSettingsPath(), "touch "+h.mark, `,"enableHooks":true`)
	if !ran(off) {
		t.Error("the administrator's hooks were switched off")
	}
}

// A subagent has the conversation's --settings, and rules for one subagent
// or one skill hold in every mode.
func TestRulesForOneSubagentAndSkill(t *testing.T) {
	for _, list := range []string{"deny", "ask"} {
		for _, mode := range []core.PermissionMode{"", core.PermBypass} {
			for _, c := range []struct {
				rule, tool string
				args       map[string]any
				hit        bool
			}{
				{"Agent(Helper)", "task", map[string]any{"agent_id": "helper", "input": "x", "wait": true}, true},
				{"Agent(other)", "task", map[string]any{"agent_id": "helper", "input": "x", "wait": true}, false},
				{"Skill(probe)", "skill", map[string]any{"name": "probe"}, true},
				{"Skill(probe *)", "skill", map[string]any{"name": "probe", "args": "a"}, true},
				{"Skill(other)", "skill", map[string]any{"name": "probe"}, false},
			} {
				t.Run(list+" "+c.rule+" "+string(mode), func(t *testing.T) {
					h := newHookHarness(t, []model.FakeTurn{callTurn(c.tool, c.args), {Text: "BODY"}, {Text: "ok"}, {Text: "ok"}})
					h.write(filepath.Join(os.Getenv("HOME"), ".claude", "skills", "probe", "SKILL.md"), "---\nname: probe\ndescription: d\n---\nBODY\n")
					h.write(config.SettingsPath(), `{"permissions":{"`+list+`":["`+c.rule+`"]}}`)
					md := map[string]string{NoApprovalQueueKey: "true"}
					if mode != "" {
						rec := httptest.NewRecorder()
						req := httptest.NewRequest("PATCH", "/v1/sessions/ses_spawner", strings.NewReader(`{"permission_mode":"`+string(mode)+`"}`))
						req.Header.Set("Content-Type", "application/json")
						if h.srv.Handler().ServeHTTP(rec, req); rec.Code != 200 {
							t.Fatal(rec.Code, rec.Body)
						}
					}
					h.turn("ses_spawner", "go", md)
					agents, _ := h.srv.Store.ListAgents(context.Background(), storeAgentNamed("helper"))
					for _, a := range agents { // it works in the background
						waitTask(t, h.srv, childTaskOf(t, h.srv, a.ID).ID)
					}
					if got := h.results(); (strings.Contains(got, "BODY") || strings.Contains(got, "dispatched")) == c.hit {
						t.Errorf("the model read %s", got)
					}
				})
			}
		}
	}
}

func TestSubagentHasTheSettingsFlag(t *testing.T) {
	h := newHookHarness(t, []model.FakeTurn{callTurn("bash", map[string]any{"command": "echo hi > made"}), {Text: "tried"}})
	h.sp.task.Metadata["settings"] = sent(t, `{"permissions":{"ask":["Bash(echo *)"],"deny":["Agent(other)"]}}`)
	h.sp.task.Metadata[NoApprovalQueueKey] = "true"
	d := &delegator{exec: h.srv.executor, parent: h.sp.task}
	if out, err := d.Delegate(context.Background(), "helper", "go"); err != nil || !strings.Contains(out, "tried") {
		t.Fatal(out, err)
	}
	if _, err := os.Stat(filepath.Join(h.project, "made")); err == nil || !strings.Contains(h.results(), "permission") {
		t.Errorf("the subagent did not ask: %s", h.results())
	}
	if _, err := d.Delegate(context.Background(), "other", "go"); err == nil || !strings.Contains(err.Error(), "Agent(other)") {
		t.Errorf("a refused subagent: %v", err)
	}
	res, err := h.sp.Spawn(context.Background(), runtime.SpawnRequest{Prompt: "go", ToolCallID: "c2"})
	if err != nil {
		t.Fatal(err)
	}
	if task := waitTask(t, h.srv, res.TaskID); task.Metadata["settings"] != h.sp.task.Metadata["settings"] {
		t.Error("a session it starts has other settings")
	}
}

// A server that others share takes rules from a conversation, nothing else.
func TestSettingsFlagOnASharedServer(t *testing.T) {
	h := newHookHarness(t, texts(3))
	h.srv.ext.localProjects = false
	if task := h.turn("ses_spawner", "go", map[string]string{"settings": sent(t, `{"permissions":{"deny":["Bash"]}}`)}); task.State != core.TaskCompleted {
		t.Error(task.State, task.Error)
	}
	for _, bad := range []string{sent(t, `{"webTools":false}`), `{"nosuch":1}`, `{"model":"x"}`} {
		if task := h.turn("ses_spawner", "go", map[string]string{"settings": bad}); task.State != core.TaskFailed || !strings.Contains(task.Error, "--settings") {
			t.Errorf("%s: %s %q", bad, task.State, task.Error)
		}
	}
}

// Card #413: in bypass mode an ask rule holds for the conversation, its
// subagents and a workflow's phases, also one from a repository's committed
// settings. Nobody can answer here, so the call is refused and names it.
func TestAskRuleInBypassHolds(t *testing.T) {
	const rule = "Bash(touch *)"
	touch := callTurn("bash", map[string]any{"command": "touch ran"})
	for name, script := range map[string][]model.FakeTurn{
		"conversation": {touch, {Text: "ok"}, {Text: "ok"}},
		"subagent":     {callTurn("task", map[string]any{"agent_id": "helper", "input": "x", "wait": true}), touch, touch, touch, {Text: "ok"}, {Text: "ok"}, {Text: "ok"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHookHarness(t, script)
			h.write(h.shared(), `{"permissions":{"ask":["`+rule+`"]}}`)
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("PATCH", "/v1/sessions/ses_spawner", strings.NewReader(`{"permission_mode":"bypassPermissions"}`))
			req.Header.Set("Content-Type", "application/json")
			if h.srv.Handler().ServeHTTP(rec, req); rec.Code != 200 {
				t.Fatal(rec.Code, rec.Body)
			}
			h.turn("ses_spawner", "go", map[string]string{NoApprovalQueueKey: "true"})
			agents, _ := h.srv.Store.ListAgents(context.Background(), storeAgentNamed("helper"))
			child := ""
			for _, a := range agents {
				if name == "subagent" {
					k := waitTask(t, h.srv, childTaskOf(t, h.srv, a.ID).ID)
					child = string(k.Execution.PermissionMode)
				}
			}
			got := h.results()
			if !strings.Contains(got, "nobody can be asked here") || !strings.Contains(got, `touch *`) || strings.Contains(got, "exit_code") {
				t.Errorf("child mode %q; the model read %s", child, got)
			}
		})
	}
}
