package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// PRD-075 and PRD-076 together: what auto mode offers never covers a
// dangerous removal.

// Every one is a question of its own; none is counted, listed or
// approvable, however often it comes.
func TestCriticalRemovalIsNotABlock(t *testing.T) {
	modes := NewModes()
	auto := func(cfg *Config) { cfg.Modes, cfg.Execution.PermissionMode = modes, core.PermAuto }
	for i := 0; i < 5; i++ {
		why, asked := criticalRun(t, deleteHome, approveOnce, auto)
		if why != "" || len(asked) != 1 || asked[0].Action != criticalAction || asked[0].TimeoutSeconds != 0 {
			t.Fatalf("run %d: %q, asked %+v", i, why, asked)
		}
	}
	unattended := func(cfg *Config) { auto(cfg); cfg.Task.Metadata[UnattendedKey] = "true" }
	for i := 0; i < 5; i++ {
		if why, asked := criticalRun(t, deleteHome, approveOnce, unattended); why == "" || len(asked) != 0 {
			t.Fatalf("unattended: %q, asked %d", why, len(asked))
		}
	}
	if b := modes.AutoBlocks("ses_1"); len(b) != 0 {
		t.Fatalf("listed: %+v", b)
	}
}

// An approval of the same text for the session does not replace the question:
// not one from the list (a text can become dangerous later, when the folder
// changes), nor one from the question about repeated blocks.
func TestSessionApprovalDoesNotCoverCriticalRemoval(t *testing.T) {
	const command = "rm -rf /home/ann/other"
	modes := NewModes()
	run := func(workspace, answer string) (string, []core.Question) {
		return criticalRun(t, command, answer, func(cfg *Config) {
			cfg.Modes, cfg.Execution.PermissionMode, cfg.Workspace = modes, core.PermAuto, workspace
		})
	}
	if why, _ := run("/home/ann/work/app", ""); why == "" {
		t.Fatal("not blocked, the test needs another command")
	}
	blocks := modes.AutoBlocks("ses_1")
	if len(blocks) != 1 {
		t.Fatalf("blocks %+v", blocks)
	}
	if _, ok := modes.ApproveAutoBlock("ses_1", blocks[0].ID, true); !ok {
		t.Fatal("not approved")
	}
	if why, asked := run("/home/ann/work/app", ""); why != "" || len(asked) != 0 {
		t.Fatalf("the approval does not work: %s", why)
	}
	// Now the same text removes the folder the work is in.
	if why, asked := run("/home/ann/other/app", ""); why == "" || len(asked) != 1 || asked[0].Action != criticalAction {
		t.Fatalf("ran without its own question: %q, asked %d", why, len(asked))
	}
	modes.allowBlocked("ses_1", autoAction{tool: "bash", detail: deleteHome}, true)
	if why, asked := criticalRun(t, deleteHome, "", func(cfg *Config) { cfg.Modes, cfg.Execution.PermissionMode = modes, core.PermAuto }); why == "" || len(asked) != 1 {
		t.Fatalf("rm -rf ~ ran without its own question: %q, asked %d", why, len(asked))
	}
}

// With denyInsteadOfPrompting the server takes the person away and makes the
// approval queue refuse: every mode refuses at once.
func TestNoPromptsRefusesCriticalRemoval(t *testing.T) {
	for _, mode := range []core.PermissionMode{core.PermManual, core.PermAcceptEdits, core.PermBypass, core.PermAuto, core.PermPlan, core.PermDontAsk} {
		for _, queue := range []bool{false, true} {
			why, asked := criticalRun(t, deleteHome, approveOnce, func(cfg *Config) {
				cfg.Execution.PermissionMode = mode
				cfg.NoPrompts, cfg.Ask, cfg.PermissionAsk = true, nil, nil
				cfg.Task.Metadata["permission_prompt_tool"] = "mcp__host__ask"
				cfg.ExternalTools = []ExternalTool{{Call: func(context.Context, json.RawMessage) (string, bool, error) {
					t.Errorf("%s: asked the permission prompt tool", mode)
					return `{"behavior":"allow"}`, false, nil
				}}}
				cfg.ExternalTools[0].Schema.Name = "mcp__host__ask"
				if queue {
					cfg.Approvals = func(context.Context, *core.Task, string, string) error { return errors.New("refused by the settings") }
				}
			})
			if why == "" || len(asked) != 0 {
				t.Errorf("%s, queue %v: %q, asked %d", mode, queue, why, len(asked))
			}
		}
	}
}
