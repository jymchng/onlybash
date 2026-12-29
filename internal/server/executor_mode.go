package server

import (
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// runPermissionMode resolves the permission mode in force for a run, exactly
// as the runtime resolves it (runtime.permissionMode + effectiveMode over the
// config the executor builds):
//   - the session's mode if one was set (shift+tab), else
//   - the task's execution mode, else
//   - permissions.defaultMode from the settings, else auto;
//   - a phase's mode ceiling applies unless the person changed the session
//     mode while the workflow was active;
//   - bypass/auto are downgraded to manual where the settings forbid them
//     (disableBypassPermissionsMode / disableAutoMode) — this applies to every
//     resolved mode, as effectiveMode does;
//   - under --bare only the managed settings count (ruleSources).
//
// When the settings cannot be read no run starts; the answer is then the
// narrowest mode.
func runPermissionMode(e *Executor, task *core.Task, session *core.Session) core.PermissionMode {
	p, err := taskPermissionSettings(task)
	if err != nil {
		return core.PermPlan
	}
	return permissionModeWith(e, task, session, p)
}

// permissionModeWith is runPermissionMode for settings already read.
func permissionModeWith(e *Executor, task *core.Task, session *core.Session, p *config.PermissionSettings) core.PermissionMode {
	m := basePermissionModeFor(e, task, session, p)
	if task != nil && !sessionOverridesCeiling(e, session) {
		m = core.NarrowPermissionMode(m, core.PermissionMode(task.Metadata[metaModeCeiling]))
	}
	return m
}

func sessionOverridesCeiling(e *Executor, session *core.Session) bool {
	if e == nil || e.srv == nil || session == nil {
		return false
	}
	return e.srv.modes.OverridesCeiling(session.ID)
}

func basePermissionModeFor(e *Executor, task *core.Task, session *core.Session, p *config.PermissionSettings) core.PermissionMode {
	m := core.PermAuto
	set := false
	if session != nil && e != nil && e.srv != nil {
		if sm, ok := e.srv.modes.Get(session.ID); ok && sm != "" {
			m, set = sm, true
		}
	}
	var defaultMode core.PermissionMode
	noBypass, noAuto := false, false
	if task != nil {
		if !set && task.Execution.PermissionMode != "" {
			m, set = task.Execution.PermissionMode, true
		}
		if dm, ok := core.ParsePermissionMode(p.DefaultMode); ok && dm != "" {
			defaultMode = dm
		}
		noBypass = p.DisableBypassPermissionsMode == "disable"
		noAuto = p.DisableAutoMode == "disable"
	}
	if !set && defaultMode != "" {
		m = defaultMode
	}
	noBypass = noBypass || restricted(task) || session != nil && session.Restricted
	if (m == core.PermBypass && noBypass) || (m == core.PermAuto && noAuto) {
		return core.PermManual
	}
	return m
}

// sandboxPolicyFor builds the base sandbox policy for a run rooted at workdir.
// Bypass permissions lifts the working-directory confinement along with the
// command path scan, so AllowHostFS is forced true in that mode.
func sandboxPolicyFor(agent *core.Agent, workdir string, mode core.PermissionMode) sandbox.Policy {
	var sb core.SandboxConfig
	if agent != nil {
		sb = agent.Sandbox
	}
	hostFS := sb.AllowHostFS || mode == core.PermBypass
	return sandbox.Policy{
		Workspace:   workdir,
		Network:     sb.Network,
		AllowHostFS: hostFS,
		PidsLimit:   sb.PidsLimit,
		AllowedEnv:  sb.AllowedEnv,
		Inherit:     true,
		Config:      sb,
	}
}
