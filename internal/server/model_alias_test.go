package server

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// opus, best, default and opusplan stand for models that the provider lists.
func TestModelAliases(t *testing.T) {
	for name, c := range map[string]struct {
		model, settings, want string
		mode                  core.PermissionMode
	}{
		"a family":              {model: "opus", want: "claude-opus-5-6"},
		"in capitals":           {model: "Sonnet", want: "claude-sonnet-5-6"},
		"best":                  {model: "best", want: "claude-opus-5-6"},
		"a model of that name":  {model: "haiku", want: "haiku"},
		"none of the family":    {model: "fable", want: "fable"},
		"a full name":           {model: "claude-opus-5-5", want: "claude-opus-5-5"},
		"default":               {model: "default", settings: `"model":"fake-1",`, want: "fake-1"},
		"default of an alias":   {model: "default", settings: `"model":"sonnet",`, want: "claude-sonnet-5-6"},
		"the setting":           {settings: `"model":"opus",`, want: "claude-opus-5-6"},
		"the setting default":   {settings: `"model":"default",`, want: "fake-1"},
		"allowed ones only":     {model: "opus", settings: `"availableModels":["claude-opus-5-5"],`, want: "claude-opus-5-5"},
		"opusplan":              {model: "opusplan", want: "claude-sonnet-5-6"},
		"opusplan, planning":    {model: "opusplan", mode: "plan", want: "claude-opus-5-6"},
		"opusplan without opus": {model: "opusplan", mode: "plan", settings: `"availableModels":["sonnet"],`, want: "claude-sonnet-5-6"},
	} {
		t.Run(name, func(t *testing.T) {
			var asked []string
			w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
				if len(req.Tools) > 0 {
					asked = append(asked, req.Model)
				}
				return answer("ok"), nil
			})
			list := `"claude-opus-5-5","claude-opus-5-6","claude-sonnet-5-6","haiku"`
			writeSettings(t, config.Home(), `{`+c.settings+`"provider":"fake","providers":{"fake":{"api":"openai","auth":"none","baseUrl":"http://127.0.0.1:1/v1","models":["fake-1",`+list+`]}}}`)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Executor, cfg.DataDir, cfg.MachineID = "local", w.srv.Config.DataDir, w.srv.Config.MachineID
			w.srv.Config = cfg
			w.srv.providers = newProviderSet(w.srv)
			md := map[string]string{ProjectDirKey: t.TempDir()}
			agent := *w.agent
			agent.Model, agent.Execution.PermissionMode = c.model, c.mode
			if err := w.srv.Store.UpdateAgent(t.Context(), &agent, agent.Version); err != nil {
				t.Fatal(err)
			}
			done := waitTask(t, w.srv, w.mustSubmit("", "hi", md))
			if done.State != core.TaskCompleted || len(asked) == 0 || asked[0] != c.want {
				t.Errorf("asked %v (%s), want %s", asked, done.Error, c.want)
			}
		})
	}
}
