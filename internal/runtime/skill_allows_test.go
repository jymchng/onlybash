package runtime_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// "When you or Claude invoke a skill, its allowed-tools field lets Claude use
// the listed tools without prompting you for approval": code.claude.com, skills,
// read 2026-12-28.
func TestAllowedToolsForTheAgent(t *testing.T) {
	const touch = "allowed-tools: Bash(touch *)"
	bare := func(cfg *runtime.Config) {
		for _, name := range []string{"HEAD", "refs"} {
			if err := os.WriteFile(filepath.Join(cfg.Workspace, name), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	// The project is trusted, the folder of --add-dir that the skill is in is not.
	added := func(cfg *runtime.Config) {
		cfg.ProjectTrusted, cfg.Skills[0].Added = true, t.TempDir()
	}
	for name, c := range map[string]struct {
		use skillUse
		ran bool
	}{
		"listed":             {skillUse{front: touch, then: "touch RAN"}, true},
		"every command":      {skillUse{front: "allowed-tools: Bash", then: "touch RAN"}, true},
		"not listed":         {skillUse{front: "allowed-tools: Bash(mkdir *)", then: "touch RAN"}, false},
		"half of it listed":  {skillUse{front: touch, then: "touch RAN && mkdir made"}, false},
		"a program's turn":   {skillUse{front: touch, then: "touch RAN", set: grantsNothing}, false},
		"no field":           {skillUse{then: "touch RAN"}, false},
		"deny rule":          {skillUse{front: touch, then: "touch RAN", set: func(cfg *runtime.Config) { cfg.Rules = &runtime.PermissionRules{Deny: []string{"Bash(touch *)"}} }}, false},
		"ask rule":           {skillUse{front: touch, then: "touch RAN", set: func(cfg *runtime.Config) { cfg.Rules = &runtime.PermissionRules{Ask: []string{"Bash(touch *)"}} }}, false},
		"approvals":          {skillUse{front: "allowed-tools: Bash", then: "touch RAN; false && onlybash hooks approve"}, false},
		"managed rules only": {skillUse{front: touch, then: "touch RAN", set: func(cfg *runtime.Config) { cfg.ManagedRulesOnly = true }}, false},
		"locked, no hooks":   {skillUse{front: touch, then: "touch RAN", set: func(cfg *runtime.Config) { cfg.HooksLocked = true }}, true},
		"locked hooks": {skillUse{front: touch, then: "touch RAN", set: func(cfg *runtime.Config) {
			cfg.HooksLocked, cfg.Skills[0].Hooks = true, json.RawMessage(`{}`)
		}}, false},
		"project":            {skillUse{scope: skills.ScopeProject, front: touch, then: "touch RAN", set: func(cfg *runtime.Config) { cfg.ProjectTrusted = true }}, true},
		"project, no trust":  {skillUse{scope: skills.ScopeProject, front: touch, then: "touch RAN", set: func(cfg *runtime.Config) { cfg.ProjectTrusted = false }}, false},
		"added, no trust":    {skillUse{scope: skills.ScopeProject, front: touch, then: "touch RAN", set: added}, false},
		"bare folder":        {skillUse{front: touch, then: "touch RAN", set: bare}, true},
		"git in bare folder": {skillUse{front: "allowed-tools: Bash", then: "touch RAN; git status", set: bare}, false},
	} {
		for _, byModel := range []bool{false, true} {
			c.use.body, c.use.mode, c.use.byModel = "Do it.", core.PermManual, byModel
			if seen := useSkill(t, c.use); seen.ran(t) != c.ran || c.ran && seen.asked > 0 {
				t.Errorf("%s, by the model %t: ran %t, asked %d times", name, byModel, seen.ran(t), seen.asked)
			}
		}
	}
}
