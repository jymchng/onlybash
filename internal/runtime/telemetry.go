package runtime

import (
	"context"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/pullrequest"
	"github.com/jymchng/onlybash/internal/telemetry"
)

// countCall counts what a finished call did besides: a pull request that an
// MCP server's tool opened.
func countCall(cfg *Config, call model.ToolCall, out toolResult) {
	if cfg.Telemetry == nil || out.IsError || out.refused || !strings.HasPrefix(call.Name, "mcp__") {
		return
	}
	if strings.HasSuffix(call.Name, "__create_pull_request") || strings.HasSuffix(call.Name, "__create_merge_request") {
		cfg.Telemetry.OpenedPR()
	}
}

var commitCommand = lazyregexp.New(`(?:^|[\n;&|(])\s*git\s+(?:-[cC]\s+\S+\s+|--?[\w-]+(?:=\S+)?\s+)*commit(?:\s|$)`)

// countCommand counts the commit and the pull request a command made.
func countCommand(cfg *Config, command string, r *toolResult) {
	if cfg.Telemetry == nil || r.IsError || r.Data["exit_code"] != 0 || r.Data["background"] == true {
		return
	}
	if commitCommand.MatchString(command) && !strings.Contains(command, "--dry-run") {
		cfg.Telemetry.Committed()
	}
	if pullrequest.Creates(command) {
		cfg.Telemetry.OpenedPR()
	}
}

// timed leaves the time a person takes to answer out of the active time.
func timed(run *telemetry.Run, ask AskFunc) AskFunc {
	if run == nil || ask == nil {
		return ask
	}
	return func(ctx context.Context, q []core.Question) (map[string]string, error) {
		run.Waiting()
		defer run.Working()
		return ask(ctx, q)
	}
}
