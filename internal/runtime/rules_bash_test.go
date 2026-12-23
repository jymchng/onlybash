package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Read(./.env) in deny stops cat .env, in bypass mode too, and the refusal
// names the rule; a command about another file runs (card #150).
func TestPathRuleStopsCommand(t *testing.T) {
	t.Parallel()
	for command, runs := range map[string]bool{"cat .env": false, "echo $(head -1 .env)": false, "cat README": true} {
		run := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": command})), textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
		run.cfg.Rules = &runtime.PermissionRules{Deny: []string{"Read(./.env)"}}
		run.cfg.Execution.PermissionMode = core.PermBypass
		if err := os.WriteFile(filepath.Join(run.workdir, ".env"), []byte("KEY=1"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		res := toolResults(run.script.requests[1])[0]
		if (ran(run) == 1) != runs || !runs && !strings.Contains(res, `denied by the rule \"Read(./.env)\"`) {
			t.Errorf("%s: ran %d times: %s", command, ran(run), res)
		}
	}
}
