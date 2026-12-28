package server

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
)

// FileChanged and ConfigChange hooks. A session with such hooks has its files
// looked at once a second from its first turn until it ends: a look at a few
// files costs nothing, and a system's own notices would need a dependency.

var (
	watchEvery = time.Second
	// watchSkills is how many rounds pass between looks at the folders of
	// skills and agents, which may hold many files.
	watchSkills = 5
	// watchIdle ends it for a terminal that is gone without a word.
	watchIdle = 12 * time.Hour
)

type fileState struct {
	there bool
	size  int64
	at    time.Time
}

// hookWatch is what is watched for one session.
type hookWatch struct {
	mu      sync.Mutex
	run     *hooks.Runner
	task    *core.Task
	session *core.Session
	request func(event string) hooks.Request
	named   []string          // by the matchers
	further []string          // by the hooks' watchPaths
	configs map[string]string // settings files, with ConfigChange's source
	folders []string          // of skills, commands and agents
	looked  bool              // at the folders, once
	turn    time.Time
	seen    map[string]fileState
	stop    context.CancelFunc
}

func stateOf(path string) fileState {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return fileState{}
	}
	return fileState{true, info.Size(), info.ModTime()}
}

// watchFiles starts or renews what a session's hooks watch, at the start of a
// turn. The hooks are those of the turn.
func (e *Executor) watchFiles(ctx context.Context, task *core.Task, session *core.Session, runner any) {
	run, _ := runner.(*hooks.Runner)
	if run == nil || !run.Has(hooks.FileChanged) && !run.Has(hooks.ConfigChange) {
		e.unwatch(session.ID)
		return
	}
	_, request, err := e.sessionHooks(ctx, session, task)
	if err != nil || request == nil {
		return
	}
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	w := e.watches[session.ID]
	if w == nil {
		w = &hookWatch{seen: map[string]fileState{}}
		if e.watches == nil {
			e.watches = map[string]*hookWatch{}
		}
		e.watches[session.ID] = w
		loop, stop := context.WithCancel(context.WithoutCancel(ctx))
		w.stop = stop
		e.watching.Go(func() { e.watchLoop(loop, session.ID, w) })
	}
	e.mu.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	w.run, w.task, w.session, w.request, w.turn, w.named = run, task, session, request, time.Now(), run.WatchList()
	w.configs, w.folders = nil, nil
	if run.Has(hooks.ConfigChange) {
		w.configs, w.folders = configFiles(settingsDir(task))
		for _, dir := range e.srv.ext.added(settingsDir(task), task.Metadata) {
			for _, r := range skills.Roots("", "", dir) {
				w.folders = append(w.folders, r.Dir)
			}
			for _, r := range agentdefs.Roots("", "", dir) {
				w.folders = append(w.folders, filepath.Join(r.Base, r.Dir))
			}
		}
	}
	w.start()
}

// configFiles are the files and folders that ConfigChange is about.
func configFiles(dir string) (files map[string]string, folders []string) {
	files = map[string]string{config.ManagedSettingsPath(): "policy_settings"}
	home, _ := os.UserHomeDir()
	if dir != "" {
		files[config.PermissionScopePath(dir, config.ScopeProject)] = "project_settings"
		files[config.PermissionScopePath(dir, config.ScopeLocal)] = "local_settings"
	}
	files[config.SettingsPath()] = "user_settings"
	project := config.ProjectFolders(dir)
	for _, r := range skills.Roots(config.Home(), home, project...) {
		folders = append(folders, r.Dir)
	}
	for _, r := range agentdefs.Roots(config.Home(), home, project...) {
		folders = append(folders, filepath.Join(r.Base, r.Dir))
	}
	return files, folders
}

type fileChange struct{ path, what, source string }

// keys are what is looked at: a source ("" for FileChanged) and a path.
func (w *hookWatch) keys(withFolders bool) map[[2]string]bool {
	out := map[[2]string]bool{}
	for _, p := range slices.Concat(w.named, w.further) {
		out[[2]string{"", p}] = true
	}
	for p, source := range w.configs {
		out[[2]string{source, p}] = true
	}
	if withFolders {
		for _, dir := range w.folders {
			_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() && strings.HasSuffix(strings.ToLower(p), ".md") {
					out[[2]string{skillFiles, p}] = true
				}
				return nil
			})
		}
	}
	return out
}

const skillFiles = "skills"

func seenKey(k [2]string) string { return k[0] + "\x00" + k[1] }

// start remembers the files that were not watched before as they are now;
// what changed on the others since the last look is still told. The caller
// holds mu.
func (w *hookWatch) start() {
	keys := w.keys(!w.looked)
	w.looked = w.looked || w.folders != nil
	for k := range keys {
		if _, known := w.seen[seenKey(k)]; !known {
			w.seen[seenKey(k)] = stateOf(k[1])
		}
	}
}

// changes compares the files with the last look. The caller holds mu.
func (w *hookWatch) changes(withFolders bool) (out []fileChange) {
	keys := w.keys(withFolders)
	if withFolders { // and those that are gone
		for key := range w.seen {
			if p, ok := strings.CutPrefix(key, skillFiles+"\x00"); ok {
				keys[[2]string{skillFiles, p}] = true
			}
		}
	}
	for k := range keys {
		now, was := stateOf(k[1]), w.seen[seenKey(k)]
		w.seen[seenKey(k)] = now
		what := "change"
		switch {
		case was.there == now.there && was.size == now.size && was.at.Equal(now.at):
			continue
		case !was.there:
			what = "add"
		case !now.there:
			what = "unlink"
		}
		out = append(out, fileChange{k[1], what, k[0]})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].source+out[i].path < out[j].source+out[j].path })
	return out
}

func (e *Executor) watchLoop(ctx context.Context, id string, w *hookWatch) {
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for round := 1; ; round++ {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		w.mu.Lock()
		if w.run == nil { // the turn has not said yet what to watch
			w.mu.Unlock()
			continue
		}
		found := w.changes(round%watchSkills == 0 && w.looked)
		run, task, session, request, old := w.run, w.task, w.session, w.request, time.Since(w.turn) > watchIdle
		w.mu.Unlock()
		for _, c := range found {
			if ctx.Err() == nil {
				e.fileChanged(ctx, w, run, task, session, request, c)
			}
		}
		if old && !e.Tracked(task.ID) {
			e.unwatch(id)
			return
		}
	}
}

func (e *Executor) fileChanged(ctx context.Context, w *hookWatch, run *hooks.Runner, task *core.Task, session *core.Session, request func(string) hooks.Request, c fileChange) {
	emit := func(kind string, data map[string]any) {
		if e.Tracked(task.ID) {
			e.recordEvent(ctx, task, session, core.Event{Type: kind, Data: data})
		} else if msg, _ := data["message"].(string); msg != "" {
			slog.Warn(msg, "event", data["event"], "session_id", session.ID)
		}
	}
	event := hooks.FileChanged
	if c.source != "" {
		event = hooks.ConfigChange
	}
	r := request(event)
	r.Kind, r.More = filepath.Base(c.path), map[string]any{"file_path": c.path, "event": c.what}
	if c.source != "" {
		r.Kind, r.More = c.source, map[string]any{"file_path": c.path}
	}
	out := run.Run(ctx, r, emit)
	if ctx.Err() != nil {
		return
	}
	if out.Decision == hooks.Block && c.source != "" && c.source != "policy_settings" {
		emit("hook.finished", map[string]any{"event": event, "outcome": "block", "message": "it refuses the change of " + termtext.Printable(c.path) +
			". OnlyBash cannot keep the old settings: undo the change in the file, or it counts from the next turn."})
	}
	if out.Watch != nil {
		w.watch(*out.Watch)
	}
}

// watch replaces the files that hooks named with watchPaths.
func (w *hookWatch) watch(paths []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.further = nil
	for _, p := range paths {
		if filepath.IsAbs(p) && len(w.further) < 1000 {
			w.further = append(w.further, filepath.Clean(p))
		}
	}
	w.start()
}

// watchPaths is watch for what a SessionStart hook named.
func (e *Executor) watchPaths(session string, paths []string) {
	e.mu.Lock()
	w := e.watches[session]
	e.mu.Unlock()
	if w != nil {
		w.watch(paths)
	}
}

// unwatch ends what watches for a session.
func (e *Executor) unwatch(session string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if w := e.watches[session]; w != nil {
		w.stop()
		delete(e.watches, session)
	}
}

// unwatchAll ends all of it and waits.
func (e *Executor) unwatchAll() {
	e.mu.Lock()
	for id, w := range e.watches {
		w.stop()
		delete(e.watches, id)
	}
	e.mu.Unlock()
	e.watching.Wait()
}
