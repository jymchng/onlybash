package runtime

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/pullrequest"
	"github.com/jymchng/onlybash/internal/telemetry"
)

// deciderKey holds who decided about the tool call that runs, in the words of
// Claude Code's telemetry; empty for a rule, a mode or a harmless tool.
type deciderKey struct{}

// hookAllows is a hook's yes, which a deny rule or plan mode can still overrule.
const hookAllows = "hook allows"

// decidedBy notes who decided. The last one counts: a hook may leave it to the
// person.
func decidedBy(ctx context.Context, who string) {
	if d, _ := ctx.Value(deciderKey{}).(*string); d != nil {
		*d = who
	}
}

// answeredBy is who decided, told from a person's answer to a permission prompt.
func answeredBy(q core.Question, answer string, err error) string {
	switch {
	case errors.Is(err, ErrDeclined):
		return "user_abort"
	case err != nil:
		return "config" // the prompt itself failed
	case answer == alwaysInProject:
		return "user_permanent"
	}
	for _, o := range q.Options[:len(q.Options)-1] { // the last is No
		if answer == o.Label {
			return "user_temporary"
		}
	}
	return "user_reject"
}

// tellOfCall tells telemetry how a tool call was decided and what came of it.
// mode is the permission mode it began in, size that of the result.
func tellOfCall(cfg *Config, st *runState, call model.ToolCall, out toolResult, who string, mode core.PermissionMode, size int, took time.Duration) {
	if cfg.Telemetry == nil {
		return
	}
	switch {
	case who == hookAllows && !out.refused:
		who = "hook"
	case who == "" || who == hookAllows:
		who = "config"
	}
	c := telemetry.Call{ID: call.ID, Arguments: call.Arguments, Mode: string(mode)}
	// Only OnlyBash's own names go out: a server's is the person's, and one
	// that no tool has is made up by the model.
	i := slices.IndexFunc(cfg.ExternalTools, func(x ExternalTool) bool { return x.Schema.Name == call.Name })
	switch {
	case i >= 0:
		c.Server, c.ServerTool = cfg.ExternalTools[i].Server, cfg.ExternalTools[i].Tool
	case strings.HasPrefix(call.Name, "mcp__"):
		c.Server, c.ServerTool, _ = strings.Cut(strings.TrimPrefix(call.Name, "mcp__"), "__")
	case st.tools.has(call.Name):
		c.Tool = claudeToolName(call.Name)
	default:
		return
	}
	cfg.Telemetry.Decided(c, !out.refused, who)
	if out.refused {
		return
	}
	failed, _ := out.Data["error"].(string)
	code, isCode := out.Data["exit_code"].(int)
	if failed == "" && isCode && code != 0 {
		failed, _ = out.Data["stderr"].(string)
	}
	cfg.Telemetry.Finished(c, telemetry.Outcome{Failed: out.IsError || isCode && code != 0, Error: failed, Source: who, Size: size, Took: took})
}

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
