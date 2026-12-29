package server

import (
	"cmp"
	"context"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Settle implements runtime.SessionSpawner. A session is never in a looser
// permission mode than the conversation that starts it has at that moment.
func (sp *spawner) Settle(ctx context.Context, req *runtime.SpawnRequest) error {
	var want core.PermissionMode
	if req.PermissionMode != "" {
		m, ok := core.ParsePermissionMode(req.PermissionMode)
		if !ok {
			return errs.Errorf("permission_mode %q: use auto, manual, acceptEdits, plan, dontAsk or bypassPermissions", req.PermissionMode)
		}
		want = m
	}
	most := sp.modeNow(ctx)
	if h := strings.TrimSpace(req.Host); h != "" && h != "local" {
		if flag := sp.flagsThatStay(); flag != "" {
			return errs.Errorf("this conversation was started with %s, which another computer would not know of: no session is started there. Do the work here, or tell the user", flag)
		}
		if want == "" { // its own default, which is not known here
			switch most {
			case core.PermAuto, core.PermBypass:
				return nil
			case core.PermAcceptEdits:
				most = core.PermManual
			}
			want = most
		}
	} else {
		dir, err := sp.resolveDir(req.ProjectDir)
		if err != nil {
			return err
		}
		req.ProjectDir = dir
		if want == "" {
			want = runPermissionMode(sp.exec, &core.Task{Metadata: map[string]string{ProjectDirKey: dir, flagKey: sp.task.Metadata[flagKey], "setting_sources": sp.task.Metadata["setting_sources"], "bare": sp.task.Metadata["bare"]}}, nil)
		}
	}
	mode := narrowMode(most, want, sp.task.Execution.ApprovalPolicy)
	if mode != want && req.Wanted == "" && req.PermissionMode != "" {
		req.Wanted = want
	}
	req.PermissionMode = string(mode)
	return nil
}

// modeNow is the permission mode of the run; a subagent's is no looser than
// that of the conversation above it.
func (sp *spawner) modeNow(ctx context.Context) core.PermissionMode {
	mode := runPermissionMode(sp.exec, sp.task, sp.session)
	if main := sp.exec.conversation(ctx, sp.task, sp.session); main != sp.session.ID {
		if m, ok := sp.exec.srv.modes.Get(main); ok {
			mode = narrowMode(m, mode, "")
		}
	}
	return mode
}

// flagsThatStay names a flag of the conversation that takes tools away or sets
// rules, "" without one.
func (sp *spawner) flagsThatStay() string {
	md := sp.task.Metadata
	settings := ""
	if f := taskFlag(sp.task); f != nil && (f.Permissions != nil || f.Sandbox != nil) {
		settings = "--settings with rules"
	}
	named := func(key, flag string) string {
		if md[key] == "" {
			return ""
		}
		return flag
	}
	return cmp.Or(named("disallowed_tools", "--disallowedTools"), named("tools", "--tools"), named(runtime.AgentToolsKey, "a tool list"), settings)
}
