package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Hooks between the runs of a session (card #263): SessionEnd, Notification
// and those of /compact. A client only says what happened. Which commands
// run, if any, is decided by hooksFor, as for a run's own hooks: from the
// settings of the project the session's last turn ran in, and only what a
// person approved.

// SessionStartKey is the task metadata key by which a client says how the
// conversation starts with this prompt: resume, clear or fork. A session's
// first prompt is a "startup" without it.
const SessionStartKey = "session_start"

// sessionStart is the source of the SessionStart a run begins with, if any.
func (e *Executor) sessionStart(ctx context.Context, task *core.Task, session *core.Session) string {
	switch src := task.Metadata[SessionStartKey]; src {
	case runtime.StartStartup, runtime.StartResume, runtime.StartClear, runtime.StartFork:
		return src
	}
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: session.ID, NoTexts: true})
	if err != nil {
		slog.Warn("look for the session's first turn", "task_id", task.ID, "err", err)
		return ""
	}
	for _, t := range tasks {
		if t.ID != task.ID && t.ParentTaskID == "" {
			return ""
		}
	}
	return runtime.StartStartup
}

// movedFrom is the folder of the session's turn before this one, "" when that
// is workdir too, or not known.
func (e *Executor) movedFrom(ctx context.Context, task *core.Task, session *core.Session, workdir string) string {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: session.ID, NoTexts: true})
	if err != nil {
		slog.Warn("look for the session's last folder", "task_id", task.ID, "err", err)
		return ""
	}
	var last *core.Task
	for _, t := range tasks {
		if t.ID != task.ID && t.ParentTaskID == "" && t.Metadata[ProjectDirKey] != "" && !t.CreatedAt.After(task.CreatedAt) && (last == nil || t.CreatedAt.After(last.CreatedAt)) {
			last = t
		}
	}
	if last == nil || projectWorkdir(task) == "" {
		return ""
	}
	if dir := filepath.Clean(last.Metadata[ProjectDirKey]); dir != workdir {
		return dir
	}
	return ""
}

// setTitle names a session, as a SessionStart hook asked.
func (e *Executor) setTitle(ctx context.Context, task *core.Task, session *core.Session, title string) {
	if r := []rune(termtext.Printable(title)); len(r) > 0 {
		title = string(r[:min(len(r), 100)])
	}
	for len(title) > 120 { // the API's limit, in bytes
		r := []rune(title)
		title = string(r[:len(r)-1])
	}
	ctx = context.WithoutCancel(ctx)
	if e.changeSession(ctx, session.ID, func(s *core.Session) { s.Title, s.TitleAuto = title, false }) {
		e.recordEvent(ctx, task, session, core.Event{Type: "session.titled", Data: map[string]any{"title": title}})
	}
}

// linkPR notes a pull request as the latest the session worked on.
func (e *Executor) linkPR(sessionID, link string) {
	e.changeSession(context.Background(), sessionID, func(s *core.Session) {
		kept := slices.DeleteFunc(slices.Clone(s.PullRequests), func(l string) bool { return l == link })
		s.PullRequests = append(kept[max(0, len(kept)-19):], link)
	})
}

// changeSession changes a stored session, again when another change came between.
func (e *Executor) changeSession(ctx context.Context, id string, change func(*core.Session)) bool {
	for attempt := 0; ; attempt++ {
		sess, err := e.srv.Store.GetSession(ctx, id)
		if err == nil {
			change(sess)
			err = e.srv.Store.UpdateSession(ctx, sess, sess.Version)
		}
		if err == nil {
			return true
		}
		if !errors.Is(err, store.ErrConflict) || attempt >= 3 {
			slog.Warn("change the session", "session_id", id, "err", err)
			return false
		}
	}
}

// sessionHooks are the hooks that may run for a session outside a run, and
// their event's common fields. Nil: none.
func (e *Executor) sessionHooks(ctx context.Context, session *core.Session, task *core.Task) (runtime.HookRunner, func(event string) hooks.Request, error) {
	if task == nil {
		return nil, nil, nil // nothing was ever run, so no project is known
	}
	task, err := e.asOpened(ctx, session, task)
	if err != nil {
		return nil, nil, err
	}
	t := *task // the run is over: nothing is required of it any more
	t.Metadata = make(map[string]string, len(task.Metadata))
	for k, v := range task.Metadata {
		if k != RequireHooksKey {
			t.Metadata[k] = v
		}
	}
	e.inheritSettingsDir(ctx, &t)
	ws, err := e.workspace(session)
	if err != nil {
		return nil, nil, err
	}
	workdir, err := findProjectWorkdir(&t)
	if err != nil {
		return nil, nil, err
	}
	if workdir == "" {
		workdir = filepath.Join(ws, "workspace")
	}
	perms, err := taskPermissionSettings(&t)
	if err != nil {
		return nil, nil, err
	}
	var known []skills.Skill
	if e.usedSkills.Any(session.ID) {
		dir := e.srv.ext.projectDir(t.Metadata[ProjectDirKey])
		known, _ = e.srv.ext.skills(dir, taskFlag(&t), t.Metadata)
	}
	run, _, _, err := e.hooksFor(ctx, &t, session, workdir, 1, known) // 1: reports nothing on the finished task
	if err != nil || run == nil {
		return nil, nil, err
	}
	title := session.Title
	if session.TitleAuto { // not a name that somebody gave
		title = ""
	}
	return run, func(event string) hooks.Request {
		return hooks.Request{Event: event, SessionID: session.ID, SessionTitle: title, TaskID: t.ID, Model: session.Model,
			TranscriptPath: filepath.Join(ws, "memory", "transcript.json"), Scratchpad: filepath.Join(ws, "workspace"), PermissionMode: string(permissionModeWith(e, &t, session, perms))}
	}, nil
}

// hookMessages collects what hooks outside a run have to say.
func hookMessages(into *[]string) hooks.Emit {
	var mu sync.Mutex // hooks of one event run at once
	return func(kind string, d map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		if msg, _ := d["message"].(string); kind == "hook.finished" && msg != "" {
			*into = append(*into, fmt.Sprintf("%v hook: %s", d["event"], msg))
		}
		if kind == "hooks.withheld" {
			*into = append(*into, fmt.Sprintf("hook not run, its script changed: %v", d["command"]))
		}
	}
}

// hookFailure says why a hook failed, from its hook.finished event. Only
// events that a person is told of have a message.
func hookFailure(d map[string]any) string {
	for _, key := range []string{"message", "error"} {
		if text, _ := d[key].(string); text != "" {
			return text
		}
	}
	if code, ok := d["exit_code"]; ok {
		return fmt.Sprintf("%v, exit code %v", d["outcome"], code)
	}
	return fmt.Sprint(d["outcome"])
}

// SessionHook runs a session's SessionEnd or Notification hooks. It does not
// stop when the caller goes away: a terminal that is closing may not wait.
func (e *Executor) SessionHook(ctx context.Context, sessionID string, in api.SessionHookRequest) (*api.SessionHookResult, error) {
	ctx = context.WithoutCancel(ctx)
	if in.Event == hooks.SessionEnd {
		e.srv.leaving.left(sessionID)
		return e.endSession(ctx, sessionID, in.Kind)
	}
	session, err := e.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	run, req, err := e.sessionHooks(ctx, session, newestTopLevelTask(ctx, e.srv.Store, sessionID))
	if err != nil || run == nil {
		return &api.SessionHookResult{}, err
	}
	r := req(in.Event)
	r.Kind = in.Kind
	res := &api.SessionHookResult{}
	failed := 0
	var mu sync.Mutex // hooks of one event run at once
	hear := func(_ string, d map[string]any) {
		mu.Lock()
		defer mu.Unlock()
		seq, _ := d["terminal_sequence"].(string)
		res.TerminalSequence += seq
		msg, _ := d["message"].(string)
		switch d["outcome"] {
		case "error", "timeout", "bad_output":
			failed++
			slog.Warn(in.Event+" hook", "source", d["source"], "err", hookFailure(d))
		default:
			if msg != "" {
				res.Messages = append(res.Messages, msg)
			}
		}
	}
	if in.Event == hooks.Notification {
		r.Message = in.Message
		run.Run(ctx, r, hear) // nothing it says is shown
		return &api.SessionHookResult{TerminalSequence: res.TerminalSequence}, nil
	}
	r.More = map[string]any{"directory": in.Message}
	run.Run(ctx, r, hear)
	if failed > 0 {
		res.Messages = append(res.Messages, fmt.Sprintf("%d of them failed; the daemon's log says why.", failed))
	}
	if runner, ok := run.(*hooks.Runner); ok && len(res.Messages) > 0 { // the agent hears of it, and answers at once if it is idle
		runner.Rewake(in.Event, "DirectoryAdded hooks the user configured ran for "+termtext.Printable(in.Message)+":\n"+strings.Join(res.Messages, "\n"))
	}
	return res, nil
}

// sessionEnd is one end of a session: due, then running, then done.
type sessionEnd struct {
	reason string
	task   string        // the last turn, once its hooks run
	done   chan struct{} // closed when res and err are there
	res    *api.SessionHookResult
	err    error
}

// finish says that nothing more comes of it, with what came.
func (d *sessionEnd) finish(res *api.SessionHookResult, err error) {
	d.res, d.err = res, err
	close(d.done)
}

// endSession runs a session's SessionEnd hooks: once for each time it is
// used, and after the work that goes on without its terminal.
func (e *Executor) endSession(ctx context.Context, sessionID, reason string) (*api.SessionHookResult, error) {
	e.mu.Lock()
	end := e.endDue[sessionID]
	if end == nil {
		end = &sessionEnd{done: make(chan struct{})}
		e.endDue[sessionID] = end
	}
	end.reason = reason
	e.mu.Unlock()
	// Set first, then looked: a turn that ends in between sees it.
	if e.sessionBusy(ctx, sessionID) {
		return &api.SessionHookResult{Later: true}, nil
	}
	e.runSessionEnd(ctx, sessionID)
	// The turn that was just over may have been first: its hooks are this
	// caller's too. Their time limit bounds the wait.
	<-end.done
	return end.res, end.err
}

// sessionBusy reports whether a turn or a goal-max run still works in it.
func (e *Executor) sessionBusy(ctx context.Context, sessionID string) bool {
	if w := e.srv.workflows; w != nil {
		if run, err := w.Active(sessionID); err == nil && run.State != core.WorkflowPaused {
			return true
		}
	}
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, NoTexts: true})
	if err != nil {
		return false
	}
	for _, t := range tasks {
		if t.ParentTaskID == "" && !t.State.Terminal() {
			return true
		}
	}
	return false
}

// turnOver runs the SessionEnd hooks that waited for a session's last turn.
func (e *Executor) turnOver(ctx context.Context, sessionID string) {
	e.mu.Lock()
	_, due := e.endDue[sessionID]
	e.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	if !due || e.sessionBusy(ctx, sessionID) {
		return
	}
	end := e.runSessionEnd(ctx, sessionID)
	if end == nil {
		return
	}
	if end.err != nil {
		slog.Warn("SessionEnd hooks", "session_id", sessionID, "err", end.err)
		return
	}
	for _, m := range end.res.Messages {
		slog.Warn(m, "session_id", sessionID)
	}
}

// runSessionEnd runs the hooks of the end that is due and returns it, done; nil
// when another caller took it.
func (e *Executor) runSessionEnd(ctx context.Context, sessionID string) *sessionEnd {
	last := newestTopLevelTask(ctx, e.srv.Store, sessionID)
	e.endMonitors(sessionID, nil)
	e.mu.Lock()
	end, before := e.endDue[sessionID], e.ended[sessionID]
	if end == nil {
		e.mu.Unlock()
		return nil
	}
	delete(e.endDue, sessionID)
	if last == nil || before != nil && before.task == last.ID {
		e.mu.Unlock()
		res, err := &api.SessionHookResult{}, error(nil)
		if last != nil {
			select {
			case <-before.done: // told already
			default:
				<-before.done // still running: nobody may take the session away
				res, err = before.res, before.err
			}
		}
		end.finish(res, err)
		return end
	}
	end.task = last.ID
	e.ended[sessionID] = end
	e.mu.Unlock()
	e.endTeam(ctx, sessionID)
	e.asyncHooks.End(sessionID)
	e.unwatch(sessionID)
	res, err := e.sessionEndHooks(ctx, sessionID, last, end)
	e.usedSkills.End(sessionID)
	end.finish(res, err)
	return end
}

func (e *Executor) sessionEndHooks(ctx context.Context, sessionID string, last *core.Task, end *sessionEnd) (*api.SessionHookResult, error) {
	res := &api.SessionHookResult{}
	session, err := e.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	run, req, err := e.sessionHooks(ctx, session, last)
	if err != nil || run == nil {
		return res, err
	}
	r := req(hooks.SessionEnd)
	r.Kind = end.reason
	run.Run(ctx, r, hookMessages(&res.Messages))
	return res, nil
}

// sessionContinues forgets an end that was due: a person is back.
func (e *Executor) sessionContinues(sessionID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if end := e.endDue[sessionID]; end != nil {
		delete(e.endDue, sessionID)
		end.finish(&api.SessionHookResult{}, nil)
	}
}
