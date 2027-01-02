package server

// File snapshots around top-level turns, and rewinding to one (PRD-059).
// internal/snapshot does the work; this file decides when, and joins it to
// the session's transcript.

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/gitpatch"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/snapshot"
	"github.com/jymchng/onlybash/internal/store"
)

// SnapshotMaintenanceInterval is how often an idle server tidies its
// snapshot stores.
const SnapshotMaintenanceInterval = 10 * time.Minute

const snapshotsOff = `file snapshots are turned off (settings "fileSnapshots")`

// newSnapshots builds the manager over the data directory.
func (s *Server) newSnapshots() (*snapshot.Manager, error) {
	dir := s.Config.DataDir
	if dir == "" {
		dir = ".onlybash"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, errs.Errorf("snapshots: %w", err)
	}
	return snapshot.New(abs, snapshot.DefaultLimits(), s.Logger), nil
}

// StartSnapshotMaintenance tidies the snapshot stores every interval while
// nothing runs, until ctx ends.
func (s *Server) StartSnapshotMaintenance(ctx context.Context, interval time.Duration) {
	idle := func() bool { return s.executor.Active() == 0 && config.FileSnapshotsEnabled("") }
	go func() {
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if idle() {
					s.snapshots.Maintain(ctx, idle)
				}
			}
		}
	}()
}

// beginSnapshot records the project's files before a top-level turn, and
// for any other run only that it is working there. Nil when there is
// nothing to end.
func (e *Executor) beginSnapshot(ctx context.Context, task *core.Task, session *core.Session, depth int) *snapshot.Turn {
	t := e.joinSnapshot(ctx, task, session, depth)
	e.takeSnapshot(ctx, task, session, t)
	return t
}

// joinSnapshot is the part of beginSnapshot that takes no time.
func (e *Executor) joinSnapshot(ctx context.Context, task *core.Task, session *core.Session, depth int) *snapshot.Turn {
	dir := projectWorkdir(task)
	if dir == "" || !config.FileSnapshotsEnabled(dir, taskFlag(task)) {
		return nil
	}
	// A session that is forgotten at its end has nothing to rewind.
	top := depth == 0 && task.Metadata["no_session_persistence"] != "true"
	return e.srv.snapshots.Join(ctx, session.ID, task.ID, dir, top)
}

func (e *Executor) takeSnapshot(ctx context.Context, task *core.Task, session *core.Session, t *snapshot.Turn) {
	if t == nil {
		return
	}
	defer e.sayWhenSlow(ctx, task, session, t, snapshotPatience)()
	e.srv.snapshots.Take(t)
	e.reportSnapshot(ctx, task, session, t)
}

// snapshotBeside is beginSnapshot while the model already reads the prompt: in
// a large project it takes seconds. What it returns waits for the snapshot, as
// every tool call does. Where a hook or the command of a skill can change files
// before the first one, the run waits at the start.
func (e *Executor) snapshotBeside(ctx context.Context, task *core.Task, session *core.Session, depth int, cfg *runtime.Config) (t *snapshot.Turn, wait func()) {
	t = e.joinSnapshot(ctx, task, session, depth)
	if t == nil || depth > 0 || cfg.Hooks != nil || strings.HasPrefix(strings.TrimSpace(task.Input), "/") {
		e.takeSnapshot(ctx, task, session, t)
		return t, func() {}
	}
	as, in := *task, *session // the run changes them
	taken := make(chan struct{})
	go func() {
		defer close(taken)
		e.takeSnapshot(ctx, &as, &in, t)
	}()
	cfg.FilesSaved = func() { <-taken }
	return t, cfg.FilesSaved
}

// endSnapshot records the files as the turn left them, after the person was
// told that it is over.
// It says nothing when the turn removed the worktree it began in, from.
func (e *Executor) endSnapshot(ctx context.Context, task *core.Task, session *core.Session, t *snapshot.Turn, from string) {
	if t == nil {
		return
	}
	e.srv.snapshots.End(ctx, t)
	if from != projectWorkdir(task) {
		if _, err := os.Stat(from); os.IsNotExist(err) {
			return
		}
	}
	e.reportSnapshot(ctx, task, session, t)
}

// snapshotPatience is how long a turn waits for a snapshot without a word.
const snapshotPatience = 2 * time.Second

// sayWhenSlow records one snapshot.waiting event if the turn still waits for
// its snapshot after patience. Call what it returns when the wait is over.
func (e *Executor) sayWhenSlow(ctx context.Context, task *core.Task, session *core.Session, turn *snapshot.Turn, patience time.Duration) func() {
	done, said := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(said)
		t := time.NewTimer(patience)
		defer t.Stop()
		select {
		case <-done:
		case <-t.C:
			if !e.srv.snapshots.IsOver(turn) {
				e.recordEvent(ctx, task, session, core.Event{Type: "snapshot.waiting", Data: map[string]any{"when": "before"}})
			}
		}
	}()
	return func() { close(done); <-said }
}

// reportSnapshot records one snapshot.failed event the first time a project's
// files could not be saved for a reason. The turn goes on. Nobody reads the
// events of a turn that is over: its reason is told in the session's next one.
func (e *Executor) reportSnapshot(ctx context.Context, task *core.Task, session *core.Session, t *snapshot.Turn) {
	why, over := e.srv.snapshots.Problem(t), e.srv.snapshots.IsOver(t)
	e.mu.Lock()
	last := e.unsaved[session.ID]
	if !over {
		delete(e.unsaved, session.ID)
	} else if why != "" {
		e.unsaved[session.ID] = why
	}
	e.mu.Unlock()
	if over {
		return
	}
	if last != "" {
		e.recordEvent(ctx, task, session, core.Event{Type: "snapshot.failed", Data: map[string]any{"reason": last, "turn": "last"}})
	}
	if why != "" {
		e.recordEvent(ctx, task, session, core.Event{Type: "snapshot.failed", Data: map[string]any{"reason": why}})
	}
}

// rewinder serves GET and POST /v1/sessions/{id}/rewind.
type rewinder struct{ srv *Server }

// ForgetSession drops what the server itself holds of a deleted session: its
// running shells, which nothing could address any more, its workflow runs
// and its snapshots.
func (r *rewinder) ForgetSession(ctx context.Context, sessionID string) {
	r.srv.executor.endTeam(ctx, sessionID)
	r.srv.executor.endMonitors(sessionID, nil)
	if r.srv.shells != nil && sessionID != "" { // List("") is every session's
		for _, sh := range r.srv.shells.List(sessionID) {
			if sh.State == runtime.ShellRunning {
				r.srv.shells.Kill(sh.ID)
			}
		}
	}
	if r.srv.workflows != nil {
		r.srv.workflows.Forget(sessionID)
	}
	r.srv.snapshots.Forget(ctx, sessionID)
	if e := r.srv.executor; e != nil {
		e.mu.Lock()
		delete(e.unsaved, sessionID)
		e.mu.Unlock()
	}
	if root, err := r.srv.DataDir(); err == nil && sessionID != "" {
		r.srv.transcripts.Forget(filepath.Join(root, "sessions", sessionID))
	}
}

func (r *rewinder) transcript(sessionID string) (*runtime.Transcript, error) {
	root, err := r.srv.DataDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(root, "sessions", sessionID, "memory", "transcript.json")
	return r.srv.transcripts.Open(path)
}

func isPrompt(e *runtime.TranscriptEntry) bool {
	return e.Role == model.RoleUser && strings.TrimSpace(e.Content) != ""
}

// filesOff says why files are not snapshotted for a session, or "".
func (r *rewinder) filesOff(ctx context.Context, session *core.Session, turns *snapshot.Turns) string {
	if session.Remote != nil {
		return "the session runs on another machine"
	}
	dir := turns.Project()
	flag := taskFlag(newestTopLevelTask(ctx, r.srv.Store, session.ID))
	if dir == "" {
		tasks, err := r.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: session.ID, Descending: true, Limit: 1})
		if err == nil && len(tasks) > 0 {
			dir = projectWorkdir(tasks[0])
		}
	}
	if !config.FileSnapshotsEnabled(dir, flag) {
		return snapshotsOff
	}
	return r.srv.snapshots.Unsupported(dir)
}

func (r *rewinder) RewindInfo(ctx context.Context, sessionID string, whole bool) (*api.RewindInfo, error) {
	session, err := r.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	turns, err := r.srv.snapshots.Turns(sessionID)
	if err != nil {
		return nil, err
	}
	tr, err := r.transcript(sessionID)
	if err != nil {
		return nil, err
	}
	out := &api.RewindInfo{Prompts: []api.RewindPrompt{}, FilesOff: r.filesOff(ctx, session, turns)}
	out.CanUndo = turns.CanUndo && out.FilesOff == ""
	out.Summaries = !config.CompactDisabled()
	at, err := runtime.SummarizedAt(tr)
	if err != nil {
		return nil, err
	}
	out.UndoSummary = !at.IsZero() && (!out.CanUndo || at.After(turns.UndoAt))
	entries, err := messages(tr, whole)
	if err != nil {
		return nil, err
	}
	if whole {
		out.Entries = entries
	}
	for i := range entries {
		e := &entries[i]
		if !isPrompt(&e.TranscriptEntry) {
			continue
		}
		shown := skills.ShownOf(e.Content, e.Shown, e.MentionBytes, e.CommandBytes)
		p := api.RewindPrompt{N: len(out.Prompts) + 1, TaskID: e.TaskID, Text: clipRunes(cmp.Or(shown.Label(), e.Content), 200), Summarized: e.Summarized}
		if e.TaskID == "" {
			p.Reason = "the prompt was sent during a turn, or before file snapshots, /branch or /compact"
		} else {
			var cerr error
			p.Files, p.Insertions, p.Deletions, cerr = turns.Changes(e.TaskID)
			if cerr != nil {
				p.Reason = cerr.Error()
			}
			p.Unfinished = turns.Unfinished(e.TaskID)
		}
		if out.FilesOff != "" {
			p.Reason = out.FilesOff
		}
		p.CanRestoreFiles = p.Reason == ""
		out.Prompts = append(out.Prompts, p)
	}
	return out, nil
}

// Diff implements api.Rewinder.
func (r *rewinder) Diff(ctx context.Context, sessionID, taskID string) (*api.SessionDiff, error) {
	session, err := r.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	turns, err := r.srv.snapshots.Turns(sessionID)
	if err != nil {
		return nil, err
	}
	if off := r.filesOff(ctx, session, turns); off != "" {
		return &api.SessionDiff{Reason: off}, nil
	}
	patch, err := r.srv.snapshots.Patch(ctx, sessionID, taskID)
	var no *snapshot.UnavailableError
	if errors.As(err, &no) {
		return &api.SessionDiff{Reason: no.Reason}, nil
	}
	if err != nil {
		return nil, err
	}
	out := &api.SessionDiff{Patch: strings.ToValidUTF8(patch.Text, "\uFFFD"), Cut: patch.Cut, Behind: patch.Behind, Sizes: patch.Sizes, RulesAsked: true}
	out.Withheld = withheld(lastOfClient(ctx, r.srv.Store, sessionID), turns.Project(), patch.Root, out.Patch)
	return out, nil
}

// withheld are the names in a patch that a Read rule of task's conversation is
// about, or all of them when its rules cannot be read.
func withheld(task *core.Task, project, root, patch string) (names []string) {
	var rules *runtime.PermissionRules
	perms, err := taskPermissionSettings(task)
	unknown := err != nil || task == nil
	if !unknown {
		rules = taskPermissionRules(task, perms)
	}
	for _, f := range gitpatch.Parse(patch) {
		for _, name := range []string{f.Path, f.Was} {
			if name != "" && (unknown || rules.RefusesRead(filepath.Join(root, filepath.FromSlash(name)), project)) {
				names = append(names, name)
			}
		}
	}
	return names
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (r *rewinder) Rewind(ctx context.Context, sessionID string, req api.RewindRequest) (*api.RewindResult, error) {
	session, err := r.srv.Store.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	tasks, err := r.srv.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		return nil, err
	}
	for _, t := range tasks {
		if !t.State.Terminal() {
			return nil, snapshot.ErrSessionBusy
		}
	}
	out := &api.RewindResult{Scope: req.Scope, Conversation: api.ConversationUnchanged}
	if req.Scope == api.RewindSummary {
		tr, err := r.transcript(sessionID)
		if err != nil {
			return nil, err
		}
		out.Conversation = api.ConversationRestored
		return out, runtime.UndoSummary(tr)
	}
	// cut drops the prompt and everything after it from the conversation.
	cut := func() error {
		tr, err := r.transcript(sessionID)
		if err != nil {
			return err
		}
		entries, err := messages(tr, true)
		if err != nil {
			return err
		}
		at := wholePromptAt(entries, req.Prompt, req.TaskID)
		switch {
		case at < 0:
			return errs.Errorf("prompt of task %s: %w", req.TaskID, store.ErrNotFound)
		case at == 0:
			out.Conversation = api.ConversationNewSession
			return nil
		}
		out.Conversation = api.ConversationCut
		if req.DryRun {
			return nil
		}
		return runtime.CutConversation(tr, at)
	}
	if req.Scope == api.RewindConversation {
		return out, cut()
	}

	turns, err := r.srv.snapshots.Turns(sessionID)
	if err != nil {
		return nil, err
	}
	if off := r.filesOff(ctx, session, turns); off != "" {
		return nil, &snapshot.UnavailableError{Reason: off}
	}
	if req.Scope == api.RewindBoth {
		// Know that the conversation can follow before a file is touched.
		dry := req.DryRun
		req.DryRun = true
		err := cut()
		req.DryRun = dry
		if err != nil {
			return nil, err
		}
	}
	sreq := snapshot.Request{Session: sessionID, TaskID: req.TaskID, Undo: req.Undo, DryRun: req.DryRun,
		OnConflict: req.OnConflict, ExpectedTree: req.ExpectedTree}
	if req.Scope == api.RewindBoth && !req.DryRun {
		out.Conversation = api.ConversationUnchanged
		sreq.Then = func(res *snapshot.Result) error {
			if len(res.Failed) > 0 {
				return nil // keep the conversation, so the rest can be tried again
			}
			if err := cut(); err != nil {
				out.Conversation, out.ConversationError = api.ConversationUnchanged, err.Error()
			}
			return nil
		}
	}
	out.Files, err = r.srv.snapshots.Restore(ctx, sreq)
	if err != nil {
		return nil, err
	}
	return out, nil
}
