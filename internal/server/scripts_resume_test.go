package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

const threeSteps = `export const meta = {name: 'w', description: 'd'}
const out = []
for (const x of ['a', 'b', 'c']) out.push(await agent('AGENT ' + x))
return out.join('+')`

// slowOn is a model whose agents answer at once, but the one for b only when
// it is let go; asked counts the requests of each.
type slowOn struct {
	mu    sync.Mutex
	asked map[string]int
	let   bool
}

func (s *slowOn) agent(ctx context.Context, prompt string) (*model.Response, error) {
	x := strings.TrimPrefix(prompt, "AGENT ")
	s.mu.Lock()
	s.asked[x]++
	wait := x == "b" && !s.let
	s.mu.Unlock()
	if wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return say(strings.ToUpper(x))
}

func (s *slowOn) count(x string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked[x]
}

func (s *slowOn) free() {
	s.mu.Lock()
	s.let = true
	s.mu.Unlock()
}

func (w *wakeHarness) post(path, body string, code int) map[string]any {
	w.t.Helper()
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
	if rec.Code != code {
		w.t.Fatalf("%s: %d %s, want %d", path, rec.Code, rec.Body, code)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

// runOf is the newest run of a session, once it is there.
func (w *wakeHarness) runOf(sid string) runtime.ShellInfo {
	w.t.Helper()
	var out runtime.ShellInfo
	eventually(w.t, "a run", func() bool {
		for _, sh := range w.srv.shells.List(sid) {
			if sh.Workflow != nil {
				out, _ = w.srv.shells.Get(sh.ID)
			}
		}
		return out.ID != ""
	})
	return out
}

func TestPauseAndResume(t *testing.T) {
	s := &slowOn{asked: map[string]int{}}
	w := newWakeHarness(t, scriptModel(map[string]any{"script": threeSteps}, s.agent))
	sid := waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions"))).SessionID
	eventually(t, "b's agent", func() bool { return s.count("b") == 1 })
	id := w.runOf(sid).ID
	w.post("/v1/shells/"+id+"/resume", "", 409) // it runs
	w.post("/v1/shells/"+id+"/pause", "", 200)
	if got := w.runOf(sid).Workflow; !got.Paused || !got.Resumable || got.Agents[0].State != runtime.ShellCompleted || got.Agents[1].State != runtime.ShellKilled {
		t.Fatalf("%+v", got)
	}
	s.free()
	next, _ := w.post("/v1/shells/"+id+"/resume", "", 200)["id"].(string)
	w.post("/v1/shells/"+id+"/resume", "", 409) // once
	eventually(t, "the end", func() bool { sh, _ := w.srv.shells.Get(next); return sh.EndedAt != nil })
	got, _ := w.srv.shells.Get(next)
	if r := got.Workflow; r.Result != "A+B+C" || !r.Agents[0].Saved || r.Agents[1].Saved || r.Resumable {
		t.Fatalf("%+v", r)
	}
	if s.count("a") != 1 || s.count("b") != 2 || s.count("c") != 1 {
		t.Fatalf("asked %v", s.asked)
	}
	if text := w.heard(sid); !strings.Contains(text, "finished") || !strings.Contains(text, "A+B+C") {
		t.Fatal(text)
	}
	w.post("/v1/shells/"+next+"/pause", "", 200) // it ended: nothing changes
	w.post("/v1/shells/sh_none/pause", "", 404)
}

func TestStoppedRunSaysSo(t *testing.T) {
	s := &slowOn{asked: map[string]int{}}
	w := newWakeHarness(t, scriptModel(map[string]any{"script": threeSteps}, s.agent))
	sid := waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions"))).SessionID
	eventually(t, "b's agent", func() bool { return s.count("b") == 1 })
	if _, ok := w.srv.shells.Kill(w.runOf(sid).ID); !ok {
		t.Fatal("no such run")
	}
	eventually(t, "the end", func() bool { return w.runOf(sid).EndedAt != nil })
	if got := w.runOf(sid).Workflow; got.Error != "it was stopped; p in /workflows resumes it" || !got.Resumable || got.Paused {
		t.Fatalf("%+v", got)
	}
}

func TestRestartAnAgent(t *testing.T) {
	s := &slowOn{asked: map[string]int{}}
	w := newWakeHarness(t, scriptModel(map[string]any{"script": threeSteps}, s.agent))
	sid := waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions"))).SessionID
	eventually(t, "b's agent", func() bool { return s.count("b") == 1 })
	id := w.runOf(sid).ID
	w.post("/v1/shells/"+id+"/agents/1/restart", "", 409) // it finished
	s.free()
	w.post("/v1/shells/"+id+"/agents/2/restart", "", 200)
	if got := w.ended(sid); got.Result != "A+B+C" || got.Agents[1].Tries != 2 || s.count("b") != 2 {
		t.Fatalf("%+v", got)
	}
}

// The model goes on from an earlier run with an edited script, by the files of
// that run, as after a restart of the daemon.
func TestResumeByTheTool(t *testing.T) {
	s := &slowOn{asked: map[string]int{}, let: true}
	args := map[string]any{"script": threeSteps}
	w := newWakeHarness(t, scriptModel(args, s.agent))
	sid := waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions"))).SessionID
	first := w.ended(sid)
	if b, err := os.ReadFile(first.Script); err != nil || string(b) != threeSteps {
		t.Fatalf("%s %v", b, err)
	}
	w.heard(sid) // or the notice comes with the next prompt
	w.quiet(sid)
	delete(args, "script")
	args["scriptPath"], args["resumeFromRunId"] = first.Script, first.RunID
	if err := os.WriteFile(first.Script, []byte(strings.Replace(threeSteps, "'c'", "'d'", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	waitTask(t, w.srv, w.start(sid, "go", withMode("bypassPermissions")))
	next := w.runOf(sid).ID
	eventually(t, "the end", func() bool { sh, _ := w.srv.shells.Get(next); return sh.EndedAt != nil })
	if got := w.runOf(sid).Workflow; got.Result != "A+B+D" || s.count("a") != 1 || s.count("b") != 1 || s.count("d") != 1 {
		t.Fatalf("%+v %v", got, s.asked)
	}
	eventually(t, "the second notice", func() bool {
		w.clock.Advance(time.Minute)
		b, _ := os.ReadFile(filepath.Join(w.srv.Config.DataDir, "sessions", sid, "memory", "transcript.json"))
		return strings.Contains(string(b), "A+B+D")
	})
	w.quiet(sid)
	for _, bad := range []string{"wf_none", "../" + first.RunID} {
		args["resumeFromRunId"] = bad
		n := len(w.srv.shells.List(sid))
		waitTask(t, w.srv, w.start(sid, "go", withMode("bypassPermissions")))
		if len(w.srv.shells.List(sid)) != n {
			t.Fatalf("resumeFromRunId %q started a run", bad)
		}
	}
}

// A script anywhere in the project counts as the repository's: it needs the
// person's yes in every mode.
func TestScriptPathInTheProject(t *testing.T) {
	s := &slowOn{asked: map[string]int{}, let: true}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "w.js"), []byte(threeSteps), 0o600); err != nil {
		t.Fatal(err)
	}
	w := newWakeHarness(t, scriptModel(map[string]any{"scriptPath": "w.js"}, s.agent))
	task := w.start("", "go", withMode("bypassPermissions", ProjectDirKey, dir))
	a := w.asked(task)
	if q := a.Questions[0].Question; !strings.Contains(q, "From this repository: ") || !strings.Contains(q, "out.join") {
		t.Fatal(q)
	}
	if s.count("a") != 0 {
		t.Fatal("it ran before the answer")
	}
	w.answer(a, a.Questions[0].Options[0].Label)
	if got := w.ended(waitTask(t, w.srv, task).SessionID); got.Result != "A+B+C" {
		t.Fatalf("%+v", got)
	}
}

func TestSaveARun(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	s := &slowOn{asked: map[string]int{}, let: true}
	w := newWakeHarness(t, scriptModel(map[string]any{"script": threeSteps}, s.agent))
	t.Setenv("HOME", home) // the harness has its own
	t.Setenv("USERPROFILE", home)
	sid := waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions", ProjectDirKey, dir))).SessionID
	w.ended(sid)
	at := "/v1/shells/" + w.runOf(sid).ID + "/save"
	for project, folder := range map[string]string{"true": dir, "false": home} {
		path := filepath.Join(folder, ".claude", "workflows", "w.js")
		if out := w.post(at, `{"project":`+project+`}`, 200); out["path"] != path || out["exists"] != nil {
			t.Fatalf("%v, want %s", out, path)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != threeSteps {
			t.Fatalf("%s %v", b, err)
		}
		if err := os.WriteFile(path, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
		if out := w.post(at, `{"project":`+project+`}`, 200); out["exists"] != true {
			t.Fatalf("%v", out)
		}
		if b, _ := os.ReadFile(path); string(b) != "mine" {
			t.Fatal("another workflow was overwritten without a word")
		}
		w.post(at, `{"project":`+project+`,"overwrite":true}`, 200)
		if b, _ := os.ReadFile(path); string(b) != threeSteps {
			t.Fatal(string(b))
		}
	}
}
