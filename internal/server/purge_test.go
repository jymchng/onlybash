//go:build unix

package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/store"
)

// purger is a server with two conversations about the project `my-app`, one
// below it with a subagent, and one each about two projects next to it.
type purger struct {
	*cleaner
	base, project string
}

func newPurger(t *testing.T) *purger {
	c := newCleaner(t, store.NewMemory())
	base := realPath(t.TempDir())
	p := &purger{cleaner: c, base: base, project: filepath.Join(base, "my-app")}
	in := func(id, dir string, more func(*core.Session, *core.Task)) {
		c.must(os.MkdirAll(filepath.Join(base, dir), 0o755))
		c.session(id, day, func(s *core.Session, k *core.Task) {
			k.Metadata = map[string]string{ProjectDirKey: filepath.Join(base, dir)}
			if more != nil {
				more(s, k)
			}
		})
		c.must(os.MkdirAll(filepath.Join(c.home, "tasks", id), 0o700))
		c.must(os.WriteFile(filepath.Join(c.home, "tasks", id, "tasks.json"), []byte(`{"tasks":[]}`), 0o600))
	}
	in("ses_a", "my-app", nil)
	in("ses_b", "my-app", func(s *core.Session, _ *core.Task) { s.Pinned = true })
	in("ses_sub", "my-app/web", nil)
	in("ses_kid", "my-app/web", func(_ *core.Session, k *core.Task) { k.ParentTaskID = "tsk_ses_sub" })
	in("ses_like", "my-app-2", nil)
	in("ses_like2", "my_app", nil)
	var history []string
	for _, dir := range []string{"my-app", "my-app/web", "my-app-2", "my-app", ""} {
		p.answers(filepath.Join(base, dir))
		line, _ := json.Marshal(map[string]any{"display": "typed\u2028in " + dir, "project": filepath.Join(base, dir), "timestamp": 1})
		history = append(history, string(line))
	}
	history = append(history, "not JSON")
	c.must(os.WriteFile(config.HistoryPath(), []byte(strings.Join(history, "\n")+"\n"), 0o600))
	c.must(os.WriteFile(filepath.Join(p.project, "main.go"), []byte("package main\n"), 0o644))
	c.must(os.MkdirAll(filepath.Join(p.project, ".onlybash"), 0o755))
	c.must(os.WriteFile(filepath.Join(p.project, ".onlybash", "settings.local.json"), []byte("{}"), 0o644))
	return p
}

// answers makes the memory of a folder and a person's answers about it.
func (p *purger) answers(dir string) {
	p.t.Helper()
	notes := filepath.Join(p.home, "projects", memory.Version(dir), "memory")
	p.must(os.MkdirAll(notes, 0o700))
	p.must(os.WriteFile(filepath.Join(notes, "MEMORY.md"), []byte("about "+dir), 0o600))
	p.must(config.AnswerOutsideImports(dir, true))
	p.must(hooks.Decide(hooks.Source{Project: dir, File: "settings.json", Hash: "h"}, hooks.Approved))
}

// files are all files below dir with their content, links as such. Locks do
// not count.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || strings.HasSuffix(p, ".lock") {
			return err
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			out[p], err = os.Readlink(p)
		case d.IsDir():
			out[p] = "folder"
		default:
			var b []byte
			b, err = os.ReadFile(p)
			out[p] = string(b)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func same(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	for p, b := range before {
		if a, ok := after[p]; !ok || a != b {
			t.Errorf("%s: %s changed", what, p)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("%s: %s is new", what, p)
		}
	}
}

func (p *purger) plan() *core.PurgePlan {
	p.t.Helper()
	plan, err := p.Purge(context.Background(), p.project, nil)
	p.must(err)
	return plan
}

func itemIDs(items []core.PurgeItem) []string {
	ids := []string{}
	for _, x := range items {
		ids = append(ids, x.ID)
	}
	return ids
}

func refusedPurge(err error) bool {
	var no api.PurgeRefused
	return errors.As(err, &no)
}

func (p *purger) all() *core.PurgePlan {
	p.t.Helper()
	plan, err := p.Purge(context.Background(), p.project, itemIDs(p.plan().Items))
	p.must(err)
	return plan
}

func (p *purger) wantLeft(want map[string]bool) {
	p.t.Helper()
	for id, stays := range want {
		if p.has(id) != stays {
			p.t.Errorf("%s is there: %v", id, !stays)
		}
		if fileExists(filepath.Join(p.home, "tasks", id)) != stays {
			p.t.Errorf("tasks of %s: %v", id, !stays)
		}
	}
}

// Card #504: every project at once, also what no folder is known of any more.
func TestPurgeEveryProject(t *testing.T) {
	p := newPurger(t)
	p.session("ses_nowhere", day, nil)
	p.must(os.MkdirAll(filepath.Join(p.home, "tasks", "ses_nowhere"), 0o700))
	home, project := files(t, p.home), files(t, p.base)
	ctx := context.Background()
	plan, err := p.Purge(ctx, core.EveryProject, nil)
	p.must(err)
	kinds, dirs := map[string]int{}, map[string]bool{}
	for _, x := range plan.Items {
		kinds[x.Kind]++
		dirs[x.Dir] = true
		if x.Problem != "" {
			t.Errorf("%+v", x)
		}
	}
	if fmt.Sprint(kinds) != "map[conversation:7 hooks:1 memory:4 prompts:1 trust:1]" || plan.Path != core.EveryProject {
		t.Fatalf("%v %+v", kinds, plan)
	}
	if !dirs[p.project] || !dirs[filepath.Join(p.base, "my_app")] {
		t.Errorf("folders %v", dirs)
	}
	same(t, "listing", home, files(t, p.home))
	done, err := p.Purge(ctx, core.EveryProject, itemIDs(plan.Items))
	p.must(err)
	for _, x := range done.Items {
		if x.Problem != "" {
			t.Errorf("%+v", x)
		}
	}
	p.wantLeft(map[string]bool{"ses_a": false, "ses_b": false, "ses_sub": false, "ses_kid": false, "ses_like": false, "ses_like2": false, "ses_nowhere": false})
	same(t, "the projects", project, files(t, p.base))
	if left, _ := os.ReadDir(filepath.Join(p.home, "projects")); len(left) != 0 {
		t.Errorf("notes are left: %v", left)
	}
	if b, err := os.ReadFile(config.HistoryPath()); err != nil || strings.Contains(string(b), "typed") {
		t.Errorf("%v\n%s", err, b)
	}
}

func TestPurgeEveryProjectWaitsForWhatRuns(t *testing.T) {
	p := newPurger(t)
	p.task("ses_a", core.TaskRunning)
	plan, err := p.Purge(context.Background(), core.EveryProject, nil)
	p.must(err)
	if len(plan.Running) == 0 {
		t.Fatalf("%+v", plan)
	}
	if _, err := p.Purge(context.Background(), core.EveryProject, itemIDs(plan.Items)); !refusedPurge(err) || !p.has("ses_like") {
		t.Errorf("%v", err)
	}
}

func TestPurgeListsAndDeletesOneProject(t *testing.T) {
	p := newPurger(t)
	home, project := files(t, p.home), files(t, p.base)
	plan := p.plan()
	kinds := map[string]int{}
	for _, x := range plan.Items {
		kinds[x.Kind]++
		if x.Problem != "" {
			t.Errorf("%+v", x)
		}
	}
	if fmt.Sprint(kinds) != "map[conversation:3 hooks:1 memory:2 prompts:1 trust:1]" || len(plan.Running) != 0 {
		t.Fatalf("%v %+v", kinds, plan)
	}
	for _, x := range plan.Items {
		want := map[string]string{"ses_sub": "what ses_sub asked", "history.jsonl": "3 prompts typed in this project",
			"folder-trust.json": "2 answers about trust in a folder", "hook-approvals.json": "2 decisions about its hooks"}[x.ID]
		if want != "" && x.What != want {
			t.Errorf("%s: %q, want %q", x.ID, x.What, want)
		}
		if x.ID == "ses_sub" && x.Dir != filepath.Join(p.project, "web") {
			t.Errorf("in %q", x.Dir)
		}
	}
	same(t, "listing", home, files(t, p.home))
	if !p.has("ses_a") {
		t.Fatal("listing deleted it")
	}

	if done := p.all(); slices.ContainsFunc(done.Items, func(x core.PurgeItem) bool { return x.Problem != "" }) || len(done.Items) != 8 {
		t.Fatalf("%+v", done)
	}
	p.wantLeft(map[string]bool{"ses_a": false, "ses_b": false, "ses_sub": false, "ses_kid": false, "ses_like": true, "ses_like2": true})
	same(t, "the projects", project, files(t, p.base))
	b, err := os.ReadFile(config.HistoryPath())
	if s := string(b); err != nil || strings.Count(s, "\n") != 3 || strings.Contains(s, `my-app"`) || !strings.Contains(s, "my-app-2") || !strings.HasSuffix(s, "not JSON\n") {
		t.Errorf("history %v:\n%s", err, s)
	}
	for _, dir := range []string{p.project, filepath.Join(p.project, "web"), filepath.Join(p.base, "my-app-2"), p.base} {
		gone := below(p.project, dir)
		if fileExists(filepath.Join(p.home, "projects", memory.Version(dir))) == gone {
			t.Errorf("memory of %s, gone: %v", dir, !gone)
		}
		for _, f := range []string{config.FolderTrustFile, hooks.StoreFile} {
			b, _ := os.ReadFile(filepath.Join(p.home, f))
			if strings.Contains(string(b), `"`+dir+`"`) == gone {
				t.Errorf("%s about %s, gone: %v", f, dir, !gone)
			}
		}
	}
	if left := p.plan(); len(left.Items) != 0 {
		t.Errorf("left: %+v", left.Items)
	}
}

// Only what the person was shown and agreed to goes.
func TestPurgeDeletesOnlyWhatIsNamed(t *testing.T) {
	p := newPurger(t)
	home := files(t, p.home)
	done, err := p.Purge(context.Background(), p.project, []string{"ses_a", "ses_like", "/etc", "../ses_b"})
	if err != nil || fmt.Sprint(itemIDs(done.Items)) != "[ses_a]" {
		t.Fatalf("%v %+v", err, done)
	}
	p.wantLeft(map[string]bool{"ses_a": false, "ses_b": true, "ses_sub": true, "ses_like": true})
	for f := range home {
		if strings.Contains(f, "ses_a") {
			delete(home, f)
		}
	}
	same(t, "the rest", home, files(t, p.home))
}

func TestPurgeRefusesWhileASessionRuns(t *testing.T) {
	ctx := context.Background()
	for name, with := range map[string]func(*purger){
		"a turn": func(p *purger) {
			p.must(p.Store.CreateTask(ctx, &core.Task{ID: "tsk_x", SessionID: "ses_a", State: core.TaskRunning, Version: 1, CreatedAt: p.now.Add(-2 * day)}))
		},
		"a question":         func(p *purger) { p.task("ses_b", core.TaskWaitingApproval) },
		"a turn below it":    func(p *purger) { p.task("ses_sub", core.TaskAccepted) },
		"a subagent":         func(p *purger) { p.task("ses_kid", core.TaskRunning) },
		"a background agent": func(p *purger) { p.shells.AgentStarted("ses_a") },
		"a goal-max run": func(p *purger) {
			p.must(p.Store.CreateWorkflowRun(ctx, &core.WorkflowRun{ID: "wfr_1", SessionID: "ses_a", Workflow: "goal-max", State: core.WorkflowRunning, Version: 1, CreatedAt: p.now}))
		},
		"an open terminal": func(p *purger) {
			h := httptest.NewServer(p.API.Handler())
			p.t.Cleanup(h.Close)
			stream, err := client.New(h.URL).StreamNotifications(ctx, map[string]string{"terminal": "t1", "viewing": "ses_a"})
			p.must(err)
			p.t.Cleanup(func() { stream.Close() })
			for i := 0; len(p.API.Viewed()) == 0 && i < 500; i++ {
				time.Sleep(10 * time.Millisecond)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPurger(t)
			with(p)
			plan := p.plan()
			if len(plan.Running) == 0 || plan.Running[0].Problem == "" {
				t.Fatalf("running: %+v", plan.Running)
			}
			home := files(t, p.home)
			if done, err := p.Purge(ctx, p.project, itemIDs(plan.Items)); !refusedPurge(err) {
				t.Fatalf("%v %+v", err, done)
			}
			same(t, "refused", home, files(t, p.home))
			p.wantLeft(map[string]bool{"ses_a": true, "ses_b": true, "ses_sub": true})
		})
	}
	// Another project's session is no reason.
	p := newPurger(t)
	p.task("ses_like", core.TaskRunning)
	if plan := p.plan(); len(plan.Running) != 0 {
		t.Fatalf("%+v", plan.Running)
	}
}

func (p *purger) task(session string, state core.TaskState) {
	p.t.Helper()
	k := &core.Task{ID: "tsk_x", SessionID: session, State: state, Version: 1, CreatedAt: p.now}
	if session == "ses_kid" {
		k.ParentTaskID = "tsk_ses_sub"
	}
	p.must(p.Store.CreateTask(context.Background(), k))
}

// What a link leads to stays, is named, and the rest goes.
func TestPurgeFollowsNoLink(t *testing.T) {
	for name, v := range map[string]struct {
		path  func(*purger) string
		stays []string // ids that cannot be deleted
	}{
		"a conversation": {func(p *purger) string { return p.folder("ses_a") }, []string{"ses_a"}},
		"a subagent's":   {func(p *purger) string { return p.folder("ses_kid") }, []string{"ses_sub"}},
		"all sessions":   {func(p *purger) string { return filepath.Join(p.home, "sessions") }, []string{"ses_a", "ses_b", "ses_sub"}},
		"a task list":    {func(p *purger) string { return filepath.Join(p.home, "tasks", "ses_b") }, []string{"ses_b"}},
		"the snapshots": {func(p *purger) string {
			p.must(os.MkdirAll(filepath.Join(p.home, "snapshots", "0123456789abcdef.git"), 0o700))
			return filepath.Join(p.home, "snapshots")
		}, []string{"ses_a", "ses_b", "ses_sub"}},
		"one store of snapshots": {func(p *purger) string {
			p.must(os.WriteFile(filepath.Join(p.folder("ses_a"), "snapshots.json"),
				[]byte(`{"version":1,"records":[{"task_id":"t","store":"0123456789abcdef","before":"x"}]}`), 0o600))
			dir := filepath.Join(p.home, "snapshots", "0123456789abcdef.git")
			p.must(os.MkdirAll(dir, 0o700))
			return dir
		}, []string{"ses_a"}},
		"a memory": {func(p *purger) string { return filepath.Join(p.home, "projects", memory.Version(p.project)) }, []string{"MEMORY"}},
		"all memory": {func(p *purger) string {
			return filepath.Join(p.home, "projects")
		}, []string{"MEMORY", "MEMORY/web"}},
		"the prompts": {func(*purger) string { return config.HistoryPath() }, []string{"history.jsonl"}},
		"the trust":   {func(p *purger) string { return filepath.Join(p.home, config.FolderTrustFile) }, []string{config.FolderTrustFile}},
		"the hooks":   {func(p *purger) string { return filepath.Join(p.home, hooks.StoreFile) }, []string{hooks.StoreFile}},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPurger(t)
			path := v.path(p)
			outside := filepath.Join(t.TempDir(), "elsewhere")
			p.must(os.Rename(path, outside))
			p.must(os.Symlink(outside, path))
			before := files(t, outside)
			want := map[string]bool{}
			for _, id := range v.stays {
				if rest, ok := strings.CutPrefix(id, "MEMORY"); ok {
					id = filepath.Join(p.home, "projects", memory.Version(p.project+rest))
				}
				want[id] = true
			}
			for _, x := range p.plan().Items {
				if (x.Problem != "") != want[x.ID] {
					t.Errorf("listed %s: %q", x.ID, x.Problem)
				}
			}
			done := p.all()
			for _, x := range done.Items {
				if (x.Problem != "") != want[x.ID] || want[x.ID] && !strings.Contains(x.Problem, path+" is a link") {
					t.Errorf("%s: %q", x.ID, x.Problem)
				}
			}
			if len(done.Items) != 8 {
				t.Errorf("%d items", len(done.Items))
			}
			same(t, "behind the link", before, files(t, outside))
			if fi, err := os.Lstat(path); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
				t.Errorf("the link: %v", err)
			}
			// Of a folder below nothing else is left by which to find its memory.
			if left := p.plan(); len(left.Items) != len(want) && name != "all memory" {
				t.Errorf("left: %+v", left.Items)
			}
		})
	}
}

// A linked OnlyBash folder is the person's choice, and a project reached
// through a link is the one it leads to.
func TestPurgeThroughALinkToTheProject(t *testing.T) {
	p := newPurger(t)
	link := filepath.Join(t.TempDir(), "link")
	p.must(os.Symlink(p.project, link))
	plan, err := p.Purge(context.Background(), link, nil)
	if err != nil || plan.Path != p.project || len(plan.Items) != 8 {
		t.Fatalf("%v %+v", err, plan)
	}
}

// The folder may be gone already.
func TestPurgeOfADeletedProject(t *testing.T) {
	p := newPurger(t)
	p.must(os.RemoveAll(p.project))
	if n := len(p.plan().Items); n != 8 {
		t.Fatalf("%d items", n)
	}
	p.all()
	p.wantLeft(map[string]bool{"ses_a": false, "ses_sub": false, "ses_like": true})
}

func TestPurgeSaysWhatStays(t *testing.T) {
	p := newPurger(t)
	custom := filepath.Join(t.TempDir(), "notes")
	p.must(os.MkdirAll(filepath.Join(custom, memory.Version(p.project)), 0o700))
	p.setting(fmt.Sprintf(`{"autoMemoryDirectory": %q}`, custom))
	at := p.now
	p.must(p.Store.CreateSchedule(context.Background(), &core.Schedule{ID: "sch_1", Name: "n", Prompt: "p", Daily: "09:00", ProjectDir: p.project,
		MachineID: "elsewhere", Status: core.ScheduleActive, Version: 1, CreatedAt: at, UpdatedAt: at}))
	stays := strings.Join(p.plan().Stays, "\n")
	for _, want := range []string{custom, "Schedules: 1 go on", "onlybash usage"} {
		if !strings.Contains(stays, want) {
			t.Errorf("no %q in\n%s", want, stays)
		}
	}
	p.all()
	if !fileExists(filepath.Join(custom, memory.Version(p.project))) {
		t.Error("deleted outside OnlyBash's folder")
	}
}

// The notes of a worktree are those of its repository, which keeps them.
func TestPurgeOfAWorktreeKeepsTheNotes(t *testing.T) {
	p := newPurger(t)
	main, tree := filepath.Join(p.base, "repo"), filepath.Join(p.base, "tree")
	admin := filepath.Join(main, ".git", "worktrees", "tree")
	p.must(os.MkdirAll(admin, 0o755))
	p.must(os.MkdirAll(tree, 0o755))
	for path, text := range map[string]string{
		filepath.Join(main, ".git", "HEAD"): "ref: refs/heads/main\n", filepath.Join(admin, "HEAD"): "ref: refs/heads/x\n",
		filepath.Join(admin, "gitdir"): filepath.Join(tree, ".git") + "\n", filepath.Join(tree, ".git"): "gitdir: " + admin + "\n",
	} {
		p.must(os.WriteFile(path, []byte(text), 0o600))
	}
	p.answers(main)
	notes := filepath.Join(p.home, "projects", memory.Version(main))
	plan, err := p.Purge(context.Background(), tree, nil)
	p.must(err)
	if !strings.Contains(strings.Join(plan.Stays, "\n"), notes) {
		t.Errorf("%+v", plan)
	}
	_, err = p.Purge(context.Background(), tree, itemIDs(plan.Items))
	p.must(err)
	if !exists(notes) {
		t.Error("the repository's notes are gone")
	}
}

func TestPurgeRefusesOtherFolders(t *testing.T) {
	p := newPurger(t)
	home := files(t, p.home)
	for _, path := range []string{"/", p.home, filepath.Join(p.home, "sessions", "ses_a", "workspace")} {
		if plan, err := p.Purge(context.Background(), path, []string{"ses_a"}); !refusedPurge(err) {
			t.Errorf("%s: %v %+v", path, err, plan)
		}
	}
	same(t, "refused", home, files(t, p.home))
}

// The home folder is a project too, but not all that is below it.
func TestPurgeOfTheHomeFolder(t *testing.T) {
	ctx := context.Background()
	p := newPurger(t)
	link := filepath.Join(t.TempDir(), "home")
	p.must(os.Symlink(p.base, link))
	t.Setenv("HOME", link)
	p.session("ses_home", day, func(_ *core.Session, k *core.Task) { k.Metadata = map[string]string{ProjectDirKey: p.base} })
	home := files(t, p.home)
	plan, err := p.Purge(ctx, p.base, nil)
	p.must(err)
	notes := filepath.Join(p.home, "projects", memory.Version(p.base))
	if got := fmt.Sprint(itemIDs(plan.Items)); got != "[ses_home history.jsonl folder-trust.json hook-approvals.json "+notes+"]" {
		t.Errorf("%s", got)
	}
	if plan.Items[1].What != "1 prompt typed in this project" || !strings.Contains(strings.Join(plan.Stays, "\n"), "Projects below it are not included") {
		t.Errorf("%+v", plan)
	}
	for _, above := range []string{filepath.Dir(p.base), filepath.Dir(filepath.Dir(p.base))} {
		if got, err := p.Purge(ctx, above, itemIDs(plan.Items)); !refusedPurge(err) {
			t.Errorf("%s: %v %+v", above, err, got)
		}
	}
	same(t, "listing and refusing", home, files(t, p.home))
	_, err = p.Purge(ctx, link, append(itemIDs(plan.Items), "ses_a", "ses_like"))
	p.must(err)
	if p.has("ses_home") || exists(notes) {
		t.Error("the home folder's own are left")
	}
	p.wantLeft(map[string]bool{"ses_a": true, "ses_b": true, "ses_sub": true, "ses_like": true})
	if n := len(p.plan().Items); n != 8 {
		t.Errorf("%d items of the project are left, want all 8", n)
	}
	// Elsewhere the folders below count, as before.
	if fmt.Sprint(p.plan().Stays) == fmt.Sprint(plan.Stays) {
		t.Error("the same is said of a project")
	}
}

func TestPurgeDropsSnapshots(t *testing.T) {
	r := newRewindRig(t, "echo x > a.txt")
	task := r.turn("", "one")
	ses := task.SessionID
	// The task is stored as completed shortly before its run ends.
	for end := time.Now().Add(20 * time.Second); r.srv.executor.active(task.ID) || r.srv.turns.inTurn(ses); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the run does not end")
		}
	}
	stores := filepath.Join(r.srv.Config.DataDir, "snapshots")
	if left, _ := os.ReadDir(stores); len(left) != 1 {
		t.Fatalf("stores %v", left)
	}
	done, err := r.srv.Purge(context.Background(), r.project, []string{ses})
	if err != nil || len(done.Items) != 1 || done.Items[0].Problem != "" || len(done.Stays) != 0 {
		t.Fatalf("%v %+v", err, done)
	}
	if left, _ := os.ReadDir(stores); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
	r.want("a.txt", "x\n")
}

func TestPurgeRoute(t *testing.T) {
	p := newPurger(t)
	h := httptest.NewServer(p.API.Handler())
	defer h.Close()
	status := func(want int, method, target, body string) {
		t.Helper()
		req, _ := http.NewRequest(method, h.URL+target, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		p.must(err)
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s %s %s: %d, want %d", method, target, body, resp.StatusCode, want)
		}
	}
	status(404, "GET", "/v1/purge?path="+p.project, "") // a server for others does not offer it
	p.API.SetPurge(p.Purge)
	status(400, "GET", "/v1/purge?path=my-app", "")
	status(400, "POST", "/v1/purge", `{"path":"`+p.project+`"}`)
	status(409, "GET", "/v1/purge?path=/", "")
	c, ctx := client.New(h.URL), context.Background()
	plan, err := c.PurgePlan(ctx, p.project)
	p.must(err)
	if len(plan.Items) != 8 || !p.has("ses_a") {
		t.Fatalf("%+v", plan)
	}
	// What OnlyBash runs may look and not delete.
	why := "a command sent this"
	p.API.SetPersonCheck(func(*http.Request) string { return why })
	status(422, "POST", "/v1/purge", `{"path":"`+p.project+`","items":["ses_a"]}`)
	status(200, "GET", "/v1/purge?path="+p.project, "")
	if !p.has("ses_a") {
		t.Fatal("deleted for a command")
	}
	why = ""
	done, err := c.Purge(ctx, p.project, []string{"ses_a"})
	if err != nil || len(done.Items) != 1 || p.has("ses_a") || !p.has("ses_b") {
		t.Fatalf("%v %+v", err, done)
	}
}

// The logs of --debug hold what was said: those that tell of a deleted
// conversation go with it.
func TestPurgeDebugLogs(t *testing.T) {
	p := newPurger(t)
	dir := filepath.Join(p.home, "debug")
	p.must(os.MkdirAll(dir, 0o700))
	for name, text := range map[string]string{
		"1.log": strings.Repeat("x", 70<<10) + "\n" + `{"session_id":"ses_a","text":"said"}`,
		"2.log": "GET /v1/sessions/ses_kid → 200\n",
		"3.log": `{"session_id":"ses_like"} ses_abc`,
	} {
		p.must(os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
	}
	p.all()
	left, _ := os.ReadDir(dir)
	if len(left) != 1 || left[0].Name() != "3.log" {
		t.Errorf("left: %v", left)
	}
}
