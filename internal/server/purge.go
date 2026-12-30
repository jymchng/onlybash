package server

// `onlybash purge PATH`: a person deletes what OnlyBash keeps about one
// project on this computer. As Claude Code's `claude purge`, it shows what goes
// first, leaves what other projects share, and follows no link out of the
// OnlyBash folder: what is behind one is named and stays.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/pin"
	"github.com/jymchng/onlybash/internal/store"
)

// realPath is path with links resolved, also where its last folders do not
// exist any more.
func realPath(path string) string {
	path = filepath.Clean(path)
	rest := ""
	for p := path; ; p = filepath.Dir(p) {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		if p == filepath.Dir(p) {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
	}
}

// below reports whether path is root or in it. Both are clean.
func below(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// linked is the first link on the way from root to the file named by rel, or
// "". root itself may be reached through one: it is the person's choice where
// the OnlyBash folder is. A junction of Windows counts as a link.
func linked(root string, rel ...string) string {
	for _, name := range rel {
		root = filepath.Join(root, name)
		fi, err := os.Lstat(root)
		if err != nil {
			return ""
		}
		if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return root
		}
	}
	return ""
}

func linkProblem(link string) string {
	if link == "" {
		return ""
	}
	return link + " is a link, which OnlyBash does not follow. Delete by hand what it leads to"
}

// purge is one look at a project.
type purge struct {
	s    *Server
	root string            // the project's folder, links resolved
	home string            // the OnlyBash folder, absolute
	data string            // DataDir, which is most often the same
	own  []string          // both, links resolved: they are no project
	all  bool              // every project: root is ""
	only bool              // root is the home folder: those below it are projects of their own
	dirs map[string]string // each folder seen: itself resolved, "" for one that is not the project's
	gone []string          // the conversations deleted, with their subagents'
}

// in reports whether dir is the project's folder or below it.
func (p *purge) in(dir string) bool {
	if p.all {
		if _, seen := p.dirs[dir]; !seen && filepath.IsAbs(dir) {
			p.dirs[dir] = realPath(dir)
		}
		return true
	}
	if !filepath.IsAbs(dir) {
		return false
	}
	real, seen := p.dirs[dir]
	if !seen {
		real = realPath(dir)
		if !below(p.root, real) || p.only && real != p.root || p.ours(real) {
			real = ""
		}
		p.dirs[dir] = real
	}
	return real != ""
}

// isHome reports whether dir is the person's home folder, or with above one
// of those it is in. Compared as files: a name can be spelled in several ways.
func isHome(dir string, above bool) bool {
	home, err := os.UserHomeDir()
	fi, serr := os.Stat(dir)
	if err != nil || serr != nil || !filepath.IsAbs(home) {
		return false
	}
	for home = realPath(home); ; home = filepath.Dir(home) {
		if hi, err := os.Stat(home); err == nil && os.SameFile(hi, fi) {
			return true
		}
		if !above || home == filepath.Dir(home) {
			return false
		}
	}
}

func (p *purge) ours(real string) bool {
	return slices.ContainsFunc(p.own, func(dir string) bool { return below(dir, real) })
}

// Purge lists what is kept about the project in the folder path. With items,
// ids of that list, it deletes these, unless a session of the project runs, and
// returns them with a Problem for each that stays. The project's own files are
// never touched.
func (s *Server) Purge(ctx context.Context, path string, items []string) (*core.PurgePlan, error) {
	data, err := s.DataDir()
	if err != nil {
		return nil, err
	}
	home, err := filepath.Abs(config.Home())
	if err != nil {
		return nil, err
	}
	p := &purge{s: s, home: home, data: data, own: []string{realPath(home), realPath(data)}, dirs: map[string]string{}}
	if p.all = path == core.EveryProject; !p.all {
		p.root = realPath(path)
		p.only = isHome(p.root, false)
	}
	switch {
	case p.all:
	case p.root == filepath.Dir(p.root) || !p.only && isHome(p.root, true):
		return nil, api.PurgeRefused(p.root + " holds more than one project; name one")
	case p.ours(p.root):
		return nil, api.PurgeRefused(p.root + " is OnlyBash's own folder, not a project")
	}
	plan, err := p.plan(ctx)
	if err != nil || items == nil {
		return plan, err
	}
	if len(plan.Running) > 0 {
		x := plan.Running[0]
		return nil, api.PurgeRefused("nothing is deleted: " + x.ID + ": " + x.Problem)
	}
	plan.Items = slices.DeleteFunc(plan.Items, func(x core.PurgeItem) bool { return !slices.Contains(items, x.ID) })
	ctx = context.WithoutCancel(ctx) // whole, once it was asked for
	gone := 0
	for i := range plan.Items {
		x := &plan.Items[i]
		if x.Problem == "" {
			if err := p.remove(ctx, x); err != nil {
				x.Problem = err.Error()
			} else {
				gone++
			}
		}
	}
	if err := p.debugLogs(); err != nil {
		plan.Items = append(plan.Items, core.PurgeItem{ID: "debug", Kind: "logs", What: "debug logs of its conversations", Problem: err.Error()})
	}
	if st, ok := s.Store.(interface{ Save() error }); ok {
		if err := st.Save(); err != nil {
			return nil, errs.Errorf("save what is left: %w", err)
		}
	}
	s.Logger.Info("purge", "deleted", gone, "left", len(plan.Items)-gone)
	plan.Stays = nil
	for dir, root := range s.snapshots.Stores() {
		if p.in(root) {
			plan.Stays = append(plan.Stays, "File snapshots in "+dir+": a conversation that is left uses them, or git could not remove them.")
		}
	}
	return plan, nil
}

// plan finds everything. It changes nothing.
func (p *purge) plan(ctx context.Context) (*core.PurgePlan, error) {
	path, where := p.root, " in this project"
	if p.all {
		path, where = core.EveryProject, ""
	}
	out := &core.PurgePlan{Path: path, Running: []core.PurgeItem{}, Items: []core.PurgeItem{}, Stays: []string{}}
	if !p.all {
		p.in(p.root)
	}
	worktrees, err := p.conversations(ctx, out)
	if err != nil {
		return nil, err
	}
	// file adds what one file of the OnlyBash folder says about the project.
	file := func(kind, name, one, more string, n int, err error) {
		x := core.PurgeItem{ID: name, Kind: kind, What: fmt.Sprintf("%d %s", n, more)}
		if n == 1 {
			x.What = "1 " + one
		}
		if x.Problem = linkProblem(linked(p.home, name)); x.Problem == "" && err != nil {
			x.What, x.Problem = name, err.Error()
		}
		if n > 0 || err != nil {
			out.Items = append(out.Items, x)
		}
	}
	n, err := config.ProjectPrompts(p.in, false)
	file("prompts", filepath.Base(config.HistoryPath()), "prompt typed"+where, "prompts typed"+where, n, err)
	n, sandboxes, err := config.ProjectTrust(p.in, false)
	file("trust", config.FolderTrustFile, "answer about trust in a folder", "answers about trust in a folder", n, err)
	n, err = hooks.ProjectDecisions(p.in, false)
	file("hooks", hooks.StoreFile, "decision about its hooks", "decisions about its hooks", n, err)
	servers, plugins := config.ProjectApprovals(p.in)
	p.memories(out)

	stays := func(n int, what string) {
		if n > 0 {
			out.Stays = append(out.Stays, fmt.Sprintf(what, n))
		}
	}
	if p.only {
		out.Stays = append(out.Stays, "Projects below it are not included; name them one by one.")
	}
	for _, dir := range worktrees {
		out.Stays = append(out.Stays, "Conversations in a git worktree outside the folder: onlybash purge "+dir)
	}
	schedules, err := p.s.Store.ListSchedules(ctx)
	if err != nil {
		return nil, err
	}
	n = 0
	for _, x := range schedules {
		if x.Status != core.ScheduleEnded && p.in(x.ProjectDir) {
			n++
		}
	}
	stays(n, "Schedules: %d go on. See onlybash schedule list and rm.")
	stays(sandboxes, "The choice of a sandbox for %d folders: without it, commands could do more than you allowed.")
	stays(servers, "What %d approved MCP servers were, so that a changed one asks again.")
	stays(plugins, "Where %d plugins may run: onlybash plugin uninstall.")
	if exists(filepath.Join(config.ReportsDir(), "report.html")) {
		out.Stays = append(out.Stays, "The reports of /insights, which are about all projects: "+config.ReportsDir())
	}
	out.Stays = append(out.Stays, "What was spent (onlybash usage).", "The daemon's log and pasted images, which are not kept by project.")
	return out, nil
}

// conversations lists those of the project and what runs in it, and returns the
// folders of its git worktrees elsewhere that have conversations too.
func (p *purge) conversations(ctx context.Context, out *core.PurgePlan) (worktrees []string, err error) {
	s := p.s
	list, err := s.Store.ListSessions(ctx, store.SessionFilter{})
	if err != nil {
		return nil, err
	}
	// A conversation is where it was last continued, as --resume finds it.
	newest, err := s.Store.ListTasks(ctx, store.TaskFilter{Resumable: true, LatestPerSession: true, Descending: true, NoTexts: true})
	if err != nil {
		return nil, err
	}
	last := map[string]string{}
	for _, k := range newest {
		last[k.SessionID] = k.Metadata[ProjectDirKey]
	}
	_, own := s.Store.(interface{ Save() error })
	for _, x := range list {
		dir := last[x.ID]
		if dir == "" {
			if dir, err = p.lastDir(ctx, x); err != nil {
				return nil, err
			}
		}
		if x.Remote != nil || dir == "" && !p.all || s.sessionFolder(x.ID) == "" ||
			!own && (x.MachineID != s.Config.MachineID || !exists(s.sessionFolder(x.ID))) {
			continue
		}
		if !p.in(dir) {
			if filepath.IsAbs(dir) && exists(dir) && p.in(pin.MainCheckout(realPath(dir))) && !slices.Contains(worktrees, dir) {
				worktrees = append(worktrees, dir)
			}
			continue
		}
		v := &verdict{CleanupSession: core.CleanupSession{ID: x.ID, Name: x.Title}}
		err := s.examine(ctx, v)
		it := core.PurgeItem{ID: x.ID, Kind: "conversation", What: shortName(v.Name), LastUsed: v.LastUsed}
		if real := p.dirs[dir]; real != p.root {
			it.Dir = real
		}
		if v.running != "" {
			run := it
			run.Problem = v.running
			out.Running = append(out.Running, run)
		}
		if errors.Is(err, errSubagent) {
			continue
		}
		if err != nil {
			it.Problem = err.Error()
		} else {
			it.Problem = linkProblem(p.links(v.ids))
		}
		out.Items = append(out.Items, it)
	}
	slices.Sort(worktrees)
	return worktrees, nil
}

// lastDir is the folder of a session whose newest turn names none, or that has
// no turn to resume.
func (p *purge) lastDir(ctx context.Context, x *core.Session) (string, error) {
	tasks, err := p.s.Store.ListTasks(ctx, store.TaskFilter{SessionID: x.ID, Descending: true})
	for _, k := range tasks {
		if dir := k.Metadata[ProjectDirKey]; dir != "" {
			return dir, err
		}
	}
	return x.Workspace, err
}

// links finds a link where the files of the sessions are.
func (p *purge) links(ids []string) string {
	for _, id := range ids {
		link := linked(p.data, "sessions", id)
		if link == "" {
			link = linked(p.home, "tasks", id)
		}
		if link == "" {
			link = linked(p.data, "snapshots")
		}
		if link == "" {
			recs, _, _ := p.s.snapshots.Records(id)
			for _, r := range recs {
				if link == "" && r.Store != "" {
					link = linked(p.data, "snapshots", r.Store+".git")
				}
			}
		}
		if link != "" {
			return link
		}
	}
	return ""
}

// memories lists the auto memory of the project's folder and of those below it
// that OnlyBash saw.
func (p *purge) memories(out *core.PurgePlan) {
	if p.all {
		p.allMemories(out)
		return
	}
	var keys []string
	for _, dir := range p.dirs {
		for dir != "" {
			if k := memory.Version(dir); !slices.Contains(keys, k) {
				keys = append(keys, k)
			}
			if dir == p.root {
				break
			}
			dir = filepath.Dir(dir)
		}
	}
	slices.Sort(keys)
	above, _ := memory.Project(p.root)
	if above != "" {
		above = config.NotesProject(above) // a worktree has those of its repository
	}
	for _, base := range config.MemoryBases() {
		if above != "" && above != p.root {
			if dir := filepath.Join(base, memory.Version(above)); exists(dir) {
				out.Stays = append(out.Stays, "Auto memory in "+dir+": it is about the whole of "+above+".")
			}
		}
		for _, k := range keys {
			dir := filepath.Join(base, k)
			if !exists(dir) {
				continue
			}
			rel, err := filepath.Rel(p.home, dir)
			if err != nil || !below(p.home, dir) {
				out.Stays = append(out.Stays, "Auto memory in "+dir+", which autoMemoryDirectory put outside OnlyBash's folder. Delete it by hand.")
				continue
			}
			out.Items = append(out.Items, core.PurgeItem{ID: dir, Kind: "memory", What: dir,
				Problem: linkProblem(linked(p.home, strings.Split(rel, string(filepath.Separator))...))})
		}
	}
}

// allMemories lists the auto memory of every project, known or not.
func (p *purge) allMemories(out *core.PurgePlan) {
	for _, base := range config.MemoryBases() {
		rel, err := filepath.Rel(p.home, base)
		if err != nil || !below(p.home, base) {
			if exists(base) {
				out.Stays = append(out.Stays, "Auto memory in "+base+", which autoMemoryDirectory put outside OnlyBash's folder. Delete it by hand.")
			}
			continue
		}
		way := strings.Split(rel, string(filepath.Separator))
		if link := linked(p.home, way...); link != "" {
			out.Items = append(out.Items, core.PurgeItem{ID: base, Kind: "memory", What: base, Problem: linkProblem(link)})
			continue
		}
		dirs, _ := os.ReadDir(base)
		for _, d := range dirs {
			dir := filepath.Join(base, d.Name())
			if link := linked(base, d.Name()); link != "" || d.IsDir() {
				out.Items = append(out.Items, core.PurgeItem{ID: dir, Kind: "memory", What: dir, Problem: linkProblem(link)})
			}
		}
	}
}

// remove deletes one item of the plan, which had no Problem.
func (p *purge) remove(ctx context.Context, x *core.PurgeItem) (err error) {
	switch x.Kind {
	case "conversation":
		return p.conversation(ctx, x.ID)
	case "memory":
		return os.RemoveAll(x.ID)
	case "prompts":
		_, err = config.ProjectPrompts(p.in, true)
	case "trust":
		_, _, err = config.ProjectTrust(p.in, true)
	case "hooks":
		_, err = hooks.ProjectDecisions(p.in, true)
	}
	return err
}

// conversation looks again while no turn can start in it, and deletes it with
// its subagents' sessions.
func (p *purge) conversation(ctx context.Context, id string) error {
	s := p.s
	v := &verdict{CleanupSession: core.CleanupSession{ID: id}}
	if err := s.examine(ctx, v); err != nil {
		return err
	}
	ids := slices.Sorted(slices.Values(v.ids))
	for _, i := range ids {
		defer s.turns.lock(i)()
	}
	v = &verdict{CleanupSession: core.CleanupSession{ID: id}}
	if err := s.examine(ctx, v); err != nil {
		return err
	}
	if v.running != "" || !slices.Equal(slices.Sorted(slices.Values(v.ids)), ids) {
		return errors.New("something runs in it now")
	}
	if link := p.links(ids); link != "" {
		return errors.New(linkProblem(link))
	}
	if err := s.API.PurgeSession(ctx, id); err != nil {
		return err
	}
	p.gone = append(p.gone, ids...)
	for _, i := range ids { // the task list it shared with its agents
		if err := os.RemoveAll(filepath.Join(p.home, "tasks", i)); err != nil {
			return err
		}
	}
	return nil
}

// debugLogs deletes the logs of --debug that tell of a deleted conversation:
// they hold what was said in it.
func (p *purge) debugLogs() (err error) {
	dir := filepath.Join(p.home, "debug")
	if len(p.gone) == 0 || linked(p.home, "debug") != "" {
		return nil
	}
	logs, _ := filepath.Glob(filepath.Join(dir, "*.log"))
	for _, log := range logs {
		if fi, serr := os.Lstat(log); serr != nil || !fi.Mode().IsRegular() {
			continue
		}
		names, rerr := namesSession(log, p.gone)
		if names {
			rerr = os.Remove(log)
		}
		err = errors.Join(err, rerr)
	}
	return err
}

// namesSession reports whether one of ids is in the file at path.
func namesSession(path string, ids []string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		// An id stands between other signs than its own.
		word, err := r.ReadSlice('"')
		for _, w := range bytes.FieldsFunc(word, func(c rune) bool { return c != '_' && (c < '0' || c > '9') && (c < 'a' || c > 'z') }) {
			if want[string(w)] {
				return true, nil
			}
		}
		switch {
		case errors.Is(err, io.EOF):
			return false, nil
		case err != nil && !errors.Is(err, bufio.ErrBufferFull):
			return false, err
		}
	}
}
