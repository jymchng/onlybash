package server

import (
	"context"
	"log/slog"
	"slices"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/plugins"
)

// Monitors of plugins (card #445). They are started at a conversation's turns,
// where the settings, the approvals and the folder's trust were just read, and
// end with the conversation: when its terminal says so, when no terminal has
// it open any more (leaving.go), and with the daemon.

// monitorTurn starts what a conversation's turn may start and ends what may
// not run any more. It returns used, extended by the monitors that wait for a
// skill.
func (e *Executor) monitorTurn(ctx context.Context, task *core.Task, session *core.Session, workdir string, list []hooks.Monitor, used func(string)) func(string) {
	e.endMonitors(session.ID, func(key string) bool {
		return slices.ContainsFunc(list, func(m hooks.Monitor) bool { return m.Key() == key })
	})
	if len(list) == 0 || task.Metadata[InteractiveKey] != "true" {
		return used
	}
	if !daemonTurn(task) { // somebody is there
		e.startMonitors(ctx, task, session, workdir, list, "")
	}
	return func(skill string) {
		if used != nil {
			used(skill)
		}
		e.startMonitors(ctx, task, session, workdir, list, skill)
	}
}

// startMonitors starts those of the skill ("" for the conversation's own) that
// this conversation has not started yet. One that ended by itself, or that the
// person stopped, stays so.
func (e *Executor) startMonitors(ctx context.Context, task *core.Task, session *core.Session, workdir string, list []hooks.Monitor, skill string) {
	var env map[string]string
	if flag := taskFlag(task); flag != nil {
		env = flag.Env
	}
	for _, m := range list {
		if m.Skill != skill {
			continue
		}
		name := plugins.Clean(m.Description)
		data := map[string]any{"plugin": m.Plugin, "name": m.Name, "description": name}
		e.monitorsMu.Lock()
		_, has := e.monitors[session.ID][m.Key()]
		if has || e.stopping() {
			e.monitorsMu.Unlock()
			continue
		}
		ex, req, err := m.Request(workdir, env)
		if err == nil {
			if e.monitors == nil {
				e.monitors = map[string]map[string]string{}
			}
			if e.monitors[session.ID] == nil {
				e.monitors[session.ID] = map[string]string{}
			}
			id := e.srv.shells.StartMonitor(session.ID, task.ID, m.Plugin, name, ex, req)
			e.monitors[session.ID][m.Key()], data["shell_id"] = id, id
		} else {
			data["error"] = err.Error()
			slog.Warn("a monitor is not started", "plugin", m.Plugin, "name", m.Name, "err", err)
		}
		e.monitorsMu.Unlock()
		e.recordEvent(ctx, task, session, core.Event{Type: "monitor.started", Data: data})
	}
}

// endMonitors ends a conversation's monitors, but for those that keep wants
// (nil: none), and waits for their end.
func (e *Executor) endMonitors(session string, keep func(key string) bool) {
	e.monitorsMu.Lock()
	defer e.monitorsMu.Unlock()
	for key, id := range e.monitors[session] {
		if keep == nil || !keep(key) {
			e.srv.shells.EndMonitor(id)
			delete(e.monitors[session], key)
		}
	}
	if len(e.monitors[session]) == 0 {
		delete(e.monitors, session)
	}
}

// monitored are the conversations that have monitors.
func (e *Executor) monitored() (ids []string) {
	e.monitorsMu.Lock()
	defer e.monitorsMu.Unlock()
	for id := range e.monitors {
		ids = append(ids, id)
	}
	return ids
}
