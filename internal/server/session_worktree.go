package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/store"
	trees "github.com/jymchng/onlybash/internal/worktree"
)

// sessionTrees moves one run's conversation into a worktree and back
// (runtime.Worktrees). What it is in is stored with the session, so later
// turns and a resumed conversation work there too.
type sessionTrees struct {
	e       *Executor
	task    *core.Task
	session *core.Session
	agent   *core.Agent
	cfg     *runtime.Config
	engine  *runtime.EngineImpl
	opened  []sandbox.Executor
}

func (s *sessionTrees) close() {
	for _, ex := range s.opened {
		_ = ex.Close()
	}
}

// worktreeFromKey is task metadata: the folder that the conversation went into
// a worktree from. It is still listed there.
const worktreeFromKey = "worktree_from"

var treeNameRE = lazyregexp.New(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,63}$`)

// madeIn is the main checkout and the top of the worktree that dir is in,
// for one in OnlyBash's own folder.
func madeIn(dir string) (main, top string) {
	main, rest, ok := strings.Cut(filepath.ToSlash(dir), "/"+worktreeDir+"/")
	if name, _, _ := strings.Cut(rest, "/"); ok && main != "" && name != "" {
		main = filepath.FromSlash(main)
		return main, filepath.Join(main, filepath.FromSlash(worktreeDir), name)
	}
	return "", ""
}

// apartOf says from which checkout a run in dir is kept apart.
func apartOf(dir string, wt *core.SessionWorktree) *runtime.Apart {
	if wt != nil && wt.Dir == dir {
		return &runtime.Apart{Top: wt.Path, Main: firstNonEmpty(wt.Repo, wt.From)}
	}
	if main, top := madeIn(dir); top != "" {
		return &runtime.Apart{Top: top, Main: main}
	}
	return nil
}

// Enter implements runtime.Worktrees.
func (s *sessionTrees) Enter(ctx context.Context, name, path string, confirm func(string) error) (*runtime.Moved, error) {
	from := projectWorkdir(s.task)
	if from == "" {
		return nil, errors.New("this conversation has no project folder")
	}
	in := s.session.Worktree
	if in != nil && in.Dir != from {
		in = nil // the person took it to another folder
	}
	main, _ := madeIn(from)
	inside := in != nil || main != ""
	if in != nil {
		main = in.Repo
	}
	if main == "" {
		if top, err := trees.Git(ctx, from, "rev-parse", "--show-toplevel"); err == nil {
			main = filepath.FromSlash(top)
		} else if path != "" {
			return nil, err
		}
	}
	wt := &core.SessionWorktree{From: from, SettingsDir: s.task.Metadata[SettingsDirKey], Repo: main}
	if in != nil { // it goes back to where it came from first
		wt.From, wt.SettingsDir = in.From, in.SettingsDir
	}
	var notes []string
	if path == "" {
		if inside {
			return nil, errors.New("you are in a worktree already: leave it with exit_worktree, or name another one with path")
		}
		if name == "" {
			name = fmt.Sprintf("wt-%06x", rand.IntN(1<<24))
		}
		if !treeNameRE.MatchString(name) {
			return nil, errs.Errorf("invalid worktree name %q: use letters, digits, '.', '_' and '-'", name)
		}
		t, err := s.e.makeWorktree(ctx, s.task, s.session, from, name, trees.Options{Branch: "worktree-" + name, Reuse: true, Fresh: s.cfg.OwnTree == ""}, s.emit) // unasked: with what is not pushed
		if err != nil {
			return nil, err
		}
		wt.Path, wt.Dir, wt.Branch, wt.Base, wt.Made, wt.Hooked = t.Path, t.Dir, t.Branch, t.Base, true, t.hooked
		notes = t.notes
	} else {
		if !filepath.IsAbs(path) {
			path = filepath.Join(from, path)
		}
		path = filepath.Clean(path)
		if !trees.Known(ctx, main, path) {
			return nil, errs.Errorf("%s is not a worktree of this repository (git worktree list shows them)", path)
		}
		if own, top := madeIn(path); top != path || !sameFolder(own, main) {
			if inside {
				return nil, errs.Errorf("from inside a worktree you can only go to one under %s", filepath.Join(main, filepath.FromSlash(worktreeDir)))
			}
			if err := confirm("Go on in the worktree " + path + "?\n\nIt is not under " + worktreeDir + ". Commands run there and may change its files."); err != nil {
				return nil, err
			}
		}
		if err := trees.Check(ctx, path, main); err != nil {
			return nil, err
		}
		wt.Path, wt.Dir = path, path
		wt.Branch, _ = trees.Git(ctx, path, "branch", "--show-current")
	}
	to, err := s.moveTo(ctx, wt.Dir, wt)
	if err != nil {
		return nil, err
	}
	on := ""
	if wt.Branch != "" {
		on = ", on the branch " + wt.Branch
	}
	to.Note = strings.Join(append(notes, ""), " ") + "The conversation works in the worktree " + wt.Path + on + ". Commands run there from now on. Files that git ignores, such as installed dependencies, are not in it."
	return to, nil
}

// Exit implements runtime.Worktrees.
func (s *sessionTrees) Exit(ctx context.Context, remove bool, confirm func(string) error) (*runtime.Moved, error) {
	in := s.session.Worktree
	if in == nil || in.Dir != projectWorkdir(s.task) {
		return nil, errors.New("this conversation did not go into a worktree with enter_worktree, so there is none to leave")
	}
	if info, err := os.Stat(in.From); err != nil || !info.IsDir() {
		return nil, errs.Errorf("the folder to go back to is gone: %s", in.From)
	}
	note := "The worktree stays at " + in.Path + "."
	if remove {
		if !in.Made {
			return nil, errors.New("the worktree was there before this conversation went into it, so it is not removed: use keep")
		}
		if other := s.e.otherIn(ctx, s.session.ID, in.Path); other != "" {
			note = "The worktree stays at " + in.Path + ", because another session works in it: " + other + "."
		} else {
			if work := workIn(ctx, in); work != "" {
				if err := confirm("Remove the worktree " + in.Path + "?\n\nIt has " + work + ". They are lost, with everything else in the folder."); err != nil {
					return nil, err
				}
			}
			var err error
			if note, err = s.remove(ctx, in); err != nil {
				return nil, err
			}
		}
	}
	to, err := s.moveTo(ctx, in.From, nil)
	if err != nil {
		return nil, err
	}
	to.Note = "The conversation works in " + in.From + " again. " + note
	return to, nil
}

// workIn is what removing the worktree would lose, "" for nothing.
func workIn(ctx context.Context, in *core.SessionWorktree) string {
	if in.Hooked { // only its maker knows
		return "maybe work of its own (a WorktreeCreate hook made it)"
	}
	return trees.Work(ctx, in.Path, madeBranch(in), in.Base)
}

// madeBranch is the branch that was made with the worktree. Another one that is
// checked out there is the person's, and stays.
func madeBranch(in *core.SessionWorktree) string { return "worktree-" + filepath.Base(in.Path) }

func (s *sessionTrees) remove(ctx context.Context, in *core.SessionWorktree) (note string, err error) {
	ctx = context.WithoutCancel(ctx)
	if in.Hooked {
		run, request, err := s.e.sessionHooks(ctx, s.session, s.task)
		if err != nil {
			return "", err
		}
		if r, _ := run.(*hooks.Runner); r != nil {
			if ok, err := r.RemoveWorktree(ctx, request(hooks.WorktreeRemove), in.Path, s.emit); ok {
				if _, there := os.Lstat(in.Path); err == nil && there == nil {
					return "The WorktreeRemove hook ran, but the folder is still there: " + in.Path + ".", nil
				}
				return "The worktree was removed.", err
			}
		}
		if in.Repo == "" || !trees.Known(ctx, in.Repo, in.Path) {
			return "The folder " + in.Path + " stays: git does not know it, and there is no WorktreeRemove hook.", nil
		}
		return "The worktree was removed; a branch that the hook made stays.", trees.Remove(ctx, in.Repo, in.Path, "")
	}
	return "The worktree and its branch were removed.", trees.Remove(ctx, in.Repo, in.Path, madeBranch(in))
}

func (s *sessionTrees) emit(kind string, data map[string]any) {
	s.e.recordEvent(context.Background(), s.task, s.session, core.Event{Type: kind, Data: data})
}

// moveTo has the run and the conversation go on in dir; wt is nil when that
// is no worktree of theirs.
func (s *sessionTrees) moveTo(ctx context.Context, dir string, wt *core.SessionWorktree) (*runtime.Moved, error) {
	e, in := s.e, s.session.Worktree
	md := inFolder(s.task.Metadata, sandboxDirs(s.task), dir, wt, in)
	next := *s.task
	next.Metadata = md
	perms, err := taskPermissionSettings(&next)
	if err != nil {
		return nil, err
	}
	flag := taskFlag(&next)
	conversation, _ := conversationPath(ctx, e.srv.Store, s.session.ID, s.task)
	ex, network, err := e.executorFor(ctx, s.agent, dir, permissionModeWith(e, &next, s.session, perms), s.cfg.ExtraDirs, sandboxDirs(&next), flag, e.asksPerson(ctx, conversation, s.task, s.session), restricted(&next) && runtime.NamesTool(next.Metadata["tools"], "bash"))
	if err != nil {
		return nil, err
	}
	s.opened = append(s.opened, ex)
	run, _, _, err := e.hooksFor(ctx, &next, s.session, dir, 1, s.cfg.Skills)
	if err != nil {
		return nil, err
	}
	if !e.changeSession(context.WithoutCancel(ctx), s.session.ID, func(sess *core.Session) { sess.Worktree = wt }) {
		return nil, errors.New("the conversation could not be saved, so it stays where it is")
	}
	s.session.Worktree = wt
	s.task.Metadata = md // a new map: others may read the old one
	s.engine.SetDelegator(e.delegatorFor(s.task, 0))
	data := map[string]any{"folder": dir}
	if wt != nil {
		data["worktree"] = wt
	}
	s.emit("session.worktree", data)
	return &runtime.Moved{Dir: dir, Apart: apartOf(dir, wt), Executor: ex, Network: network, NetworkOff: !network && config.SandboxNetworkOff(flag),
		Sandbox: SandboxInfo(ex, sandboxDirs(&next), flag), Hooks: run}, nil
}

// inFolder is a task's metadata for work in dir: the settings stay those of
// the project, and a sandbox chosen where it was holds in the new folder.
func inFolder(md map[string]string, sandboxed []string, dir string, wt, was *core.SessionWorktree) map[string]string {
	md = maps.Clone(md)
	md[ProjectDirKey] = dir
	delete(md, worktreeFromKey)
	switch {
	case wt != nil:
		md[worktreeFromKey] = wt.From
		md[SettingsDirKey] = firstNonEmpty(wt.SettingsDir, wt.From)
	case was != nil && was.SettingsDir != "":
		md[SettingsDirKey] = was.SettingsDir
	default:
		delete(md, SettingsDirKey)
	}
	if d := strings.Join(sandboxedDirs(sandboxed), "\n"); d != "" {
		md[sandboxDirsKey] = d
	}
	return md
}

// enterStored has a turn work in the worktree its conversation is in. One
// that is gone, or in which git now acts on the main checkout, is left.
func (e *Executor) enterStored(ctx context.Context, task *core.Task, session *core.Session) {
	wt := session.Worktree
	if wt == nil || task.Metadata[ProjectDirKey] == "" {
		return
	}
	dir := filepath.Clean(task.Metadata[ProjectDirKey])
	if dir != wt.From && dir != wt.Dir {
		return // it was resumed somewhere else
	}
	why := ""
	if info, err := os.Stat(wt.Dir); err != nil || !info.IsDir() {
		why = "it is gone"
	} else if err := trees.Check(ctx, wt.Path, firstNonEmpty(wt.Repo, wt.From)); err != nil {
		why = err.Error()
	}
	if why == "" {
		task.Metadata = inFolder(task.Metadata, sandboxDirs(task), wt.Dir, wt, nil)
		return
	}
	if ctx.Err() != nil {
		return
	}
	task.Metadata = inFolder(task.Metadata, sandboxDirs(task), wt.From, nil, wt)
	e.changeSession(context.WithoutCancel(ctx), session.ID, func(s *core.Session) { s.Worktree = nil })
	session.Worktree = nil
	e.recordEvent(ctx, task, session, core.Event{Type: "session.worktree", Data: map[string]any{"folder": wt.From,
		"message": "The conversation left the worktree " + wt.Path + ": " + why + ". It goes on in " + wt.From + "."}})
}

// otherIn names another session that works at path, "" for none. A terminal may
// show one that is idle, so any session of a person that was there counts; a
// subagent's does while it runs.
func (e *Executor) otherIn(ctx context.Context, session, path string) string {
	tasks, err := e.srv.Store.ListTasks(ctx, store.TaskFilter{ProjectDir: path, LatestPerSession: true})
	if err != nil {
		slog.Warn("look for other sessions in a worktree", "err", err)
		return "it could not be checked"
	}
	i := slices.IndexFunc(tasks, func(t *core.Task) bool {
		if t.SessionID == session || t.SessionID == "" {
			return false
		}
		if !t.State.Terminal() {
			return true
		}
		last := newestTopLevelTask(ctx, e.srv.Store, t.SessionID) // it may have left
		return last != nil && last.ParentTaskID == "" && isWithin(last.Metadata[ProjectDirKey], path)
	})
	if i < 0 {
		return ""
	}
	return tasks[i].SessionID
}

func sameFolder(a, b string) bool {
	x, errX := os.Stat(a)
	y, errY := os.Stat(b)
	return errX == nil && errY == nil && os.SameFile(x, y)
}

func isWithin(dir, path string) bool {
	rel, err := filepath.Rel(path, dir)
	return err == nil && filepath.IsLocal(rel)
}
