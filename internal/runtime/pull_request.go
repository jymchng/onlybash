package runtime

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/pullrequest"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// linkPR notes the pull request a command that succeeded was about: the one
// its output names, or after a push the open one of the branch.
func linkPR(ctx context.Context, cfg *Config, ws *Workspace, command string, r *toolResult) {
	if cfg.LinkPR == nil || r.IsError || r.Data["exit_code"] != 0 || r.Data["background"] == true {
		return
	}
	link := ""
	switch {
	case pullrequest.Works(command):
		out, _ := r.Data["stdout"].(string)
		link = pullrequest.In(out)
	case pullrequest.Pushes(command) && !envvar.Truthy("ONLYBASH_DISABLE_NONESSENTIAL_TRAFFIC") && config.TrustedRepository(ws.Workspace):
		// Where commands run, so inside the same sandbox.
		res, err := cfg.Executor.Exec(ctx, sandbox.ExecRequest{Dir: ws.Workspace, Timeout: 5 * time.Second, MaxOutput: 1 << 16,
			Command: shellCommand("GH_PROMPT_DISABLED=1 gh pr view --json url,state 2>/dev/null")})
		var pr struct{ URL, State string }
		if err == nil && res != nil && res.ExitCode == 0 && json.Unmarshal([]byte(res.Stdout), &pr) == nil && pr.State == "OPEN" {
			link = pullrequest.In(pr.URL)
		}
	}
	if link != "" {
		cfg.LinkPR(link)
	}
}
