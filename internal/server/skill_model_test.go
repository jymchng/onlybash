package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/store"
)

// Card #403: model and effort of a skill count for the turn in which a person
// types its name, within availableModels, and a project's skill does not choose
// another provider.
func TestSkillModelAndEffort(t *testing.T) {
	const small = `"provider":"fake","model":"fake-1","providers":{"fake":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:1/v1","models":["fake-1","small","claude-haiku-4-5","claude-haiku-5-5"]},
		"other":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:1/v1","models":["far"]}}`
	for name, c := range map[string]struct {
		field, settings string
		project         bool
		model, problem  string
	}{
		"a model":                  {field: "small", model: "small"},
		"a Claude family":          {field: "haiku", model: "claude-haiku-5-5"},
		"the one in use":           {field: "fake-1", model: "fake-1"},
		"inherit":                  {field: "inherit", model: "fake-1"},
		"an entry of agentModels":  {field: "opus", settings: `"agentModels":{"opus":"small"},`, model: "small"},
		"unknown":                  {field: "nope", model: "fake-1", problem: "is not in the /model list of this provider and has no entry in the setting agentModels"},
		"not allowed":              {field: "fake/small", settings: `"availableModels":["fake-1"],`, model: "fake-1", problem: "is not allowed by the settings (availableModels, deniedModels)"},
		"a project's, same place":  {field: "fake/small", project: true, model: "small"},
		"a project's, other place": {field: "other/far", project: true, model: "fake-1", problem: "names a provider other than the conversation's, which only your own files may do"},
	} {
		t.Run(name, func(t *testing.T) {
			var asked []model.Request
			w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
				if len(req.Tools) > 0 { // not the title's
					asked = append(asked, req)
				}
				return answer("ok"), nil
			})
			writeSettings(t, config.Home(), "{"+c.settings+small+"}")
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Executor, cfg.DataDir, cfg.MachineID = "local", w.srv.Config.DataDir, w.srv.Config.MachineID
			w.srv.Config = cfg
			w.srv.providers = newProviderSet(w.srv)
			project := t.TempDir()
			root := config.Home()
			if c.project {
				root = filepath.Join(project, ".onlybash")
			}
			dir := filepath.Join(root, "skills", "probe")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\neffort: high\nmodel: "+c.field+"\n---\nDo it"), 0o600); err != nil {
				t.Fatal(err)
			}
			md := map[string]string{ProjectDirKey: project, "effort": "low"}
			first := waitTask(t, w.srv, w.mustSubmit("", "/probe", md))
			second := waitTask(t, w.srv, w.mustSubmit(first.SessionID, "and now", md))
			if first.State != core.TaskCompleted || second.State != core.TaskCompleted || len(asked) != 2 {
				t.Fatalf("%q %q, %d requests", first.Error, second.Error, len(asked))
			}
			if asked[0].Model != c.model || asked[0].Effort != "high" {
				t.Errorf("with the skill: %s, %s", asked[0].Model, asked[0].Effort)
			}
			if asked[1].Model != "fake-1" || asked[1].Effort != "low" {
				t.Errorf("after it: %s, %s", asked[1].Model, asked[1].Effort)
			}
			// Behind another skill in the same message it counts too.
			plain := filepath.Join(config.Home(), "skills", "plain")
			if err := os.MkdirAll(plain, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(plain, "SKILL.md"), []byte("Plain"), 0o600); err != nil {
				t.Fatal(err)
			}
			md[InteractiveKey] = "true"
			if waitTask(t, w.srv, w.mustSubmit("", "/plain /probe x", md)); len(asked) != 3 || asked[2].Model != c.model || asked[2].Effort != "high" {
				t.Errorf("behind another: %d requests, %s, %s", len(asked), asked[len(asked)-1].Model, asked[len(asked)-1].Effort)
			}
			said := ""
			w.srv.executor.flushEvents(first.ID)
			events, _ := w.srv.Store.ListEvents(context.Background(), first.ID, 0, 0)
			for _, ev := range events {
				if ev.Type == "skill.model" {
					said, _ = ev.Data["problem"].(string)
				}
			}
			if said != c.problem {
				t.Errorf("said %q", said)
			}
		})
	}
}

// A skill that names its model does not choose who judges its calls.
func TestSkillModelDoesNotJudge(t *testing.T) {
	t.Run("here", func(t *testing.T) { skillModelJudge(t, "") })
	t.Run("in a subagent", func(t *testing.T) { skillModelJudge(t, "context: fork\nbackground: false\n") })
}

func skillModelJudge(t *testing.T, head string) {
	var asked []string
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		if len(req.Tools) == 0 {
			return answer("ok"), nil
		}
		if asked = append(asked, req.Model); len(asked) > 1 {
			return answer("ok"), nil
		}
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"./ob-not-there.sh"}`}}}}, nil
	})
	writeSettings(t, config.Home(), `{"provider":"fake","model":"fake-1","providers":{"fake":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:1/v1","models":["fake-1","small"]}}}`)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Executor, cfg.DataDir, cfg.MachineID = "local", w.srv.Config.DataDir, w.srv.Config.MachineID
	w.srv.Config = cfg
	w.srv.providers = newProviderSet(w.srv)
	project := t.TempDir()
	dir := filepath.Join(project, ".onlybash", "skills", "probe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\nmodel: small\n"+head+"---\nDo it"), 0o600); err != nil {
		t.Fatal(err)
	}
	waitTask(t, w.srv, w.mustSubmit("", "/probe", map[string]string{ProjectDirKey: project}))
	tasks, _ := w.srv.Store.ListTasks(context.Background(), store.TaskFilter{})
	judge := ""
	for _, task := range tasks {
		w.srv.executor.flushEvents(task.ID)
		events, _ := w.srv.Store.ListEvents(context.Background(), task.ID, 0, 0)
		for _, ev := range events {
			if ev.Type == "auto_mode.check" {
				judge, _ = ev.Data["model"].(string)
			}
		}
	}
	if len(asked) == 0 || asked[0] != "small" || judge != "fake-1" {
		t.Fatalf("the agent's model %q, the judge's %q", asked, judge)
	}
}
