package runtime_test

import (
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Card #518: a command that sandbox.excludedCommands names runs outside the
// sandbox, by the usual permissions and without the prompt for leaving it.
func TestExcludedCommandsRunOutside(t *testing.T) {
	for name, c := range map[string]struct {
		command string
		mode    core.PermissionMode
		rules   func(*runtime.PermissionRules)
		runs    bool
		outside bool
	}{
		"named":             {command: "docker ps", mode: core.PermBypass, runs: true, outside: true},
		"not named":         {command: "npm ci && docker ps", mode: core.PermBypass, runs: true},
		"nobody to ask":     {command: "docker ps", mode: core.PermManual},
		"an allow rule":     {command: "docker ps", mode: core.PermManual, rules: func(r *runtime.PermissionRules) { r.Allow = []string{"Bash(docker *)"} }, runs: true, outside: true},
		"a deny rule":       {command: "docker ps", mode: core.PermBypass, rules: func(r *runtime.PermissionRules) { r.Deny = []string{"Bash(docker *)"} }},
		"never outside":     {command: "docker ps", mode: core.PermBypass, rules: func(r *runtime.PermissionRules) { r.Deny = []string{"BashUnsandboxed"} }, runs: true},
		"asked for outside": {command: "docker ps", mode: core.PermBypass, rules: func(r *runtime.PermissionRules) { r.Ask = []string{"BashUnsandboxed(docker *)"} }, runs: true},
		"plan":              {command: "docker rm x", mode: core.PermPlan},
	} {
		t.Run(name, func(t *testing.T) {
			tr, _ := escalateRun(t, "", func(cfg *runtime.Config) {
				cfg.Sandbox.Excluded, cfg.Sandbox.AutoAllow = []string{"docker *"}, c.mode == core.PermManual || c.mode == core.PermPlan
				cfg.Rules = &runtime.PermissionRules{}
				if c.rules != nil {
					c.rules(cfg.Rules)
				}
				cfg.Execution.PermissionMode = c.mode
			}, call("c1", "bash", map[string]any{"command": c.command}))
			got := requests(tr)
			got = slices.DeleteFunc(got, func(r sandbox.ExecRequest) bool { return r.Command != c.command })
			if (len(got) == 1) != c.runs || c.runs && got[0].Unsandboxed != c.outside {
				t.Errorf("ran %+v", got)
			}
		})
	}
}
