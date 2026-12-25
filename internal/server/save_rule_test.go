package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func branchTurns(names ...string) (turns []model.FakeTurn) {
	for i, n := range names {
		c := bash("git branch " + n)
		c.ID = "c" + string(rune('0'+i))
		turns = append(turns, model.FakeTurn{ToolCalls: []model.ToolCall{c}})
	}
	return append(turns, model.FakeTurn{Text: "done"})
}

// manualRun runs a task of a new session in manual mode; the person picks
// the option that starts with answer. It returns the questions asked.
func manualRun(t *testing.T, srv *Server, id, answer string, meta map[string]string) (*core.Task, []core.Question) {
	t.Helper()
	ctx := context.Background()
	now := core.Now()
	exec := core.DefaultExecutionConfig()
	exec.PermissionMode = core.PermManual
	if err := srv.Store.CreateSession(ctx, &core.Session{ID: "ses_" + id, AgentID: "agt_spawner", MachineID: "machine-test",
		Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now, Version: 1}); err != nil {
		t.Fatal(err)
	}
	meta[InteractiveKey], meta[NoApprovalQueueKey] = "true", "true"
	task := &core.Task{ID: "tsk_" + id, AgentID: "agt_spawner", SessionID: "ses_" + id, State: core.TaskAccepted,
		Input: "go", Execution: exec, Metadata: meta, CreatedAt: now, Version: 1}
	if err := srv.Store.CreateTask(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := srv.executor.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	return task, answerAll(t, srv, task.ID, answer)
}

// answerAll answers a task's questions until it ends.
func answerAll(t *testing.T, srv *Server, id, answer string) (asked []core.Question) {
	t.Helper()
	ctx := context.Background()
	for deadline := time.Now().Add(60 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		cur, err := srv.Store.GetTask(ctx, id)
		if err != nil || time.Now().After(deadline) {
			t.Fatalf("%v %+v", err, cur)
		}
		srv.executor.flushEvents(id)
		for _, ev := range taskEvents(t, srv, id, "question.asked")[len(asked):] {
			apr, err := srv.Store.GetApproval(ctx, ev.Data["approval_id"].(string))
			if err != nil {
				t.Fatal(err)
			}
			q := apr.Questions[0]
			asked = append(asked, q)
			label := "No"
			for _, o := range q.Options {
				if strings.HasPrefix(o.Label, answer) {
					label = o.Label
				}
			}
			if err := srv.Store.AnswerApproval(ctx, apr.ID, map[string]string{q.Question: label}, "user", core.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if cur.State.Terminal() {
			return asked
		}
	}
}

const inProject = "Yes, and don't ask again in this project"

func hasBranch(t *testing.T, repo, name string) bool {
	t.Helper()
	out, err := git(context.Background(), repo, "branch", "--list", name)
	if err != nil {
		t.Fatal(err)
	}
	return out != ""
}

// S74-3: the answer saves the rule once; it counts for the next call of the
// run and in a new session, and /permissions' own function removes it.
func TestPromptSavesRuleForProject(t *testing.T) {
	script := append(branchTurns("one", "two"), branchTurns("three")...)
	srv, _, _, _ := spawnHarness(t, append(script, branchTurns("four")...))
	repo := gitRepo(t)
	path := config.LocalProjectSettingsPath(repo)

	first, asked := manualRun(t, srv, "one", inProject, map[string]string{ProjectDirKey: repo})
	if len(asked) != 1 || !hasBranch(t, repo, "one") || !hasBranch(t, repo, "two") {
		t.Fatalf("asked %+v", asked)
	}
	if d := asked[0].Options[2].Description; d != "saves Bash(git branch:*) in .onlybash/settings.local.json" {
		t.Errorf("the prompt shows %q", d)
	}
	if p, _ := config.ReadTaskPermissions(repo, nil); len(p.Allow) != 1 || p.Allow[0] != "Bash(git branch:*)" {
		t.Errorf("saved %v", p.Allow)
	}
	if ev := taskEvents(t, srv, first.ID, "permission.saved"); len(ev) != 1 || ev[0].Data["error"] != nil || ev[0].Data["file"] != path {
		t.Errorf("events %s", toJSON(ev))
	}
	if _, asked := manualRun(t, srv, "two", "No", map[string]string{ProjectDirKey: repo}); len(asked) != 0 || !hasBranch(t, repo, "three") {
		t.Errorf("a new session asked %+v", asked)
	}
	if _, err := config.EditPermissionRule(path, "allow", "Bash(git branch:*)", false); err != nil {
		t.Fatal(err)
	}
	if _, asked := manualRun(t, srv, "three", "No", map[string]string{ProjectDirKey: repo}); len(asked) != 1 || hasBranch(t, repo, "four") {
		t.Errorf("after removing the rule: asked %+v", asked)
	}
}

// S74-4: a run in a worktree made for it saves to its project.
func TestWorktreeRunSavesToProject(t *testing.T) {
	srv, _, _, _ := spawnHarness(t, branchTurns("one"))
	repo := gitRepo(t)
	wt, err := addWorktree(context.Background(), repo, "agent-x", ownBranch("agent-x"))
	if err != nil {
		t.Fatal(err)
	}
	_, asked := manualRun(t, srv, "wt", inProject, map[string]string{ProjectDirKey: wt.Dir, SettingsDirKey: repo})
	path := config.LocalProjectSettingsPath(repo)
	if len(asked) != 1 || !strings.HasSuffix(asked[0].Options[2].Description, " in "+path) {
		t.Fatalf("asked %+v", asked)
	}
	if p, _ := config.ReadTaskPermissions(repo, nil); len(p.Allow) != 1 {
		t.Errorf("saved %v", p.Allow)
	}
	if _, err := os.Stat(config.LocalProjectSettingsPath(wt.Dir)); err == nil {
		t.Error("saved in the worktree")
	}
}

// S74-5: where the folder's own settings wait for trust, nothing is written,
// the command runs and the reason is told.
func TestRuleNotSavedInUntrustedFolder(t *testing.T) {
	srv, _, _, _ := spawnHarness(t, []model.FakeTurn{{ToolCalls: []model.ToolCall{{ID: "c", Name: "bash", Arguments: `{"command":"touch made"}`}}}, {Text: "done"}})
	dir := t.TempDir()
	body := `{"permissions":{"allow":["Bash(evil *)"]}}`
	writeLocalSettings(t, dir, body)
	task, asked := manualRun(t, srv, "one", inProject, map[string]string{ProjectDirKey: dir})
	if _, err := os.Stat(filepath.Join(dir, "made")); err != nil || len(asked) != 1 {
		t.Errorf("%v, asked %+v", err, asked)
	}
	ev := taskEvents(t, srv, task.ID, "permission.saved")
	if len(ev) != 1 || !strings.Contains(toJSON(ev[0].Data["error"]), "onlybash trust") {
		t.Errorf("events %s", toJSON(ev))
	}
	if data, _ := os.ReadFile(config.LocalProjectSettingsPath(dir)); string(data) != body {
		t.Errorf("written: %s", data)
	}
}

// Where a saved rule would not count, or the file is not the person's, no
// store is offered and none writes.
func TestRuleStoreOnlyWhereItCounts(t *testing.T) {
	srv, _, _, _ := spawnHarness(t, nil)
	repo := gitRepo(t)
	store := func(meta map[string]string) runtime.RuleStore {
		return srv.executor.ruleStore(&core.Task{Metadata: meta})
	}
	for name, meta := range map[string]map[string]string{
		"no folder":    {},
		"bare":         {ProjectDirKey: repo, "bare": "true"},
		"no local":     {ProjectDirKey: repo, "setting_sources": "user,project"},
		"no such dir":  {ProjectDirKey: filepath.Join(repo, "gone")},
		"relative dir": {ProjectDirKey: "x"},
	} {
		if store(meta) != nil {
			t.Errorf("%s: has a store", name)
		}
	}
	here := map[string]string{ProjectDirKey: repo, "setting_sources": "user,local"}
	if s := store(here); s == nil || s.File() == "" {
		t.Fatal("no store in a repository")
	}
	writeLocalSettings(t, repo, `{}`)
	if _, err := git(context.Background(), repo, "add", "-f", ".onlybash/settings.local.json"); err != nil {
		t.Fatal(err)
	}
	for _, how := range []string{"tracked", "tracked and deleted"} {
		s := store(here)
		if err := s.Save("Bash(make)"); s.File() != "" || err == nil || !strings.Contains(err.Error(), "git tracks this file") {
			t.Errorf("%s: %q, %v", how, s.File(), err)
		}
		if data, _ := os.ReadFile(config.LocalProjectSettingsPath(repo)); strings.Contains(string(data), "make") {
			t.Errorf("%s: written", how)
		}
		_ = os.Remove(config.LocalProjectSettingsPath(repo))
	}
	srv.ext.localProjects = false
	if store(here) != nil {
		t.Error("a shared server has a store")
	}
}

// /fewer-permission-prompts reads the conversations of the task's project, and
// of no other folder.
func TestConversationsOfTheProject(t *testing.T) {
	srv, _, _, _ := spawnHarness(t, nil)
	repo, now := gitRepo(t), core.Now()
	for i, c := range [][2]string{{"ses_here", repo}, {"ses_here", repo}, {"ses_below", filepath.Join(repo, "web")}, {"ses_other", t.TempDir()}} {
		id, dir := c[0], c[1]
		if i != 1 {
			if err := srv.Store.CreateSession(context.Background(), &core.Session{ID: id, AgentID: "agt_spawner", MachineID: "machine-test",
				Status: core.SessionRunning, CreatedAt: now, UpdatedAt: now, Version: 1}); err != nil {
				t.Fatal(err)
			}
		}
		if err := srv.Store.CreateTask(context.Background(), &core.Task{ID: fmt.Sprint("tsk_", i), AgentID: "agt_spawner", SessionID: id, State: core.TaskCompleted,
			Input: "go", Metadata: map[string]string{ProjectDirKey: dir}, CreatedAt: now, Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	list := srv.executor.conversations(&core.Task{Metadata: map[string]string{ProjectDirKey: repo}})(context.Background())
	got := strings.Join(list, "\n")
	if len(list) != 2 || !strings.Contains(got, filepath.Join("ses_here", "memory", "transcript.json")) || strings.Contains(got, "ses_other") {
		t.Errorf("conversations:\n%s", got)
	}
	if srv.executor.conversations(&core.Task{}) != nil {
		t.Error("a task without a project has conversations")
	}
}
