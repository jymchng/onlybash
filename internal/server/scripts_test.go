package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// Workflow scripts (PRD-081) with the real engine and a model that is a
// function.

const countScript = `export const meta = {name: 'count', description: 'Counts things', phases: [{title: 'Look'}]}
phase('Look')
const got = await parallel(['a', 'b'].map(x => () => agent('AGENT ' + x + ' ' + (args ?? 'none'), {label: x})))
return 'RESULT ' + got.join('+')`

// scriptModel answers "go" with a call of the workflow tool, agents with fn.
func scriptModel(args map[string]any, fn func(ctx context.Context, prompt string) (*model.Response, error)) func(context.Context, model.Request) (*model.Response, error) {
	return func(ctx context.Context, req model.Request) (*model.Response, error) {
		switch last := lastMessage(req); {
		case strings.HasPrefix(last, "AGENT"):
			return fn(ctx, last)
		case last == "go":
			return toolCall("c1", "workflow", args), nil
		}
		return say("ok")
	}
}

func echo(_ context.Context, prompt string) (*model.Response, error) {
	return say(strings.ToLower(prompt))
}

// testMode carries the mode to start, which puts it where it belongs.
const testMode = "test_mode"

// start posts a prompt of a conversation in the mode of meta.
func (w *wakeHarness) start(sid, input string, meta map[string]string) string {
	w.t.Helper()
	mode := core.PermissionMode(meta[testMode])
	delete(meta, testMode)
	if sid != "" {
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, httptest.NewRequest("PATCH", "/v1/sessions/"+sid, strings.NewReader(`{"permission_mode":"`+string(mode)+`"}`)))
		if rec.Code != 200 {
			w.t.Fatalf("mode: %d %s", rec.Code, rec.Body)
		}
	}
	a, err := w.srv.Store.GetAgent(context.Background(), w.agent.ID)
	if err == nil {
		a.Execution.PermissionMode = mode
		err = w.srv.Store.UpdateAgent(context.Background(), a, a.Version)
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return w.mustSubmit(sid, input, meta)
}

func withMode(mode string, more ...string) map[string]string {
	m := map[string]string{InteractiveKey: "true", testMode: mode}
	for i := 0; i < len(more); i += 2 {
		m[more[i]] = more[i+1]
	}
	return m
}

// asked waits for the question of a workflow.
func (w *wakeHarness) asked(task string) *core.Approval {
	w.t.Helper()
	var a *core.Approval
	eventually(w.t, "a question", func() bool {
		list, _ := w.srv.Store.ListApprovals(context.Background(), task, core.ApprovalPending)
		if len(list) > 0 {
			a = list[0]
		}
		return a != nil
	})
	return a
}

func (w *wakeHarness) answer(a *core.Approval, label string) {
	w.t.Helper()
	b, _ := json.Marshal(map[string]any{"answers": map[string]string{a.Questions[0].Question: label}})
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/approvals/"+a.ID+"/answer", strings.NewReader(string(b))))
	if rec.Code != 200 {
		w.t.Fatalf("answer: %d %s", rec.Code, rec.Body)
	}
}

func (w *wakeHarness) questions(task string) int {
	list, _ := w.srv.Store.ListApprovals(context.Background(), task, "")
	return len(list)
}

// heard is the text of the first notice of the session.
func (w *wakeHarness) heard(sid string) string {
	w.t.Helper()
	var text string
	eventually(w.t, "the end of the workflow", func() bool {
		b, _ := os.ReadFile(filepath.Join(w.srv.Config.DataDir, "sessions", sid, "memory", "transcript.json"))
		if i := strings.Index(string(b), "Workflow \\\""); i >= 0 {
			text = string(b)[i:]
			return true
		}
		w.clock.Advance(time.Minute) // a wake brings it
		return false
	})
	return text
}

// ended waits for the session's run and returns what became of it.
func (w *wakeHarness) ended(sid string) *runtime.ScriptInfo {
	w.t.Helper()
	var info *runtime.ScriptInfo
	eventually(w.t, "the end of the run", func() bool {
		for _, sh := range w.srv.shells.List(sid) {
			if sh.Workflow != nil && sh.State != runtime.ShellRunning {
				whole, _ := w.srv.shells.Get(sh.ID)
				info = whole.Workflow
			}
		}
		return info != nil
	})
	return info
}

func TestScriptRunsBesideTheConversation(t *testing.T) {
	w := newWakeHarness(t, scriptModel(map[string]any{"script": countScript, "args": "x"}, echo))
	id := w.start("", "go", withMode("bypassPermissions"))
	done := waitTask(t, w.srv, id)
	if done.State != core.TaskCompleted || w.questions(id) != 0 {
		t.Fatalf("%s %s, %d questions", done.State, done.Error, w.questions(id))
	}
	if got := w.heard(done.SessionID); !strings.Contains(got, "RESULT agent a x+agent b x") {
		t.Fatal(got)
	}
}

// A script that lists phases and does not begin the first has its agents there.
func TestScriptFirstPhase(t *testing.T) {
	src := `export const meta = {name: 'w', description: 'd', phases: [{title: 'One'}, {title: 'Two'}]}
await agent('AGENT a')
phase('Two')
await agent('AGENT b')
return 'x'`
	for phases, want := range map[string]string{"": "One Two", ", phases: [{title: 'One'}, {title: 'Two'}]": " Two"} {
		w := newWakeHarness(t, scriptModel(map[string]any{"script": strings.Replace(src, phases, "", 1)}, echo))
		got := w.ended(waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions"))).SessionID)
		if s := got.Agents[0].Phase + " " + got.Agents[1].Phase; s != want {
			t.Errorf("without %q the agents are in %q, want %q", phases, s, want)
		}
	}
}

// The person sees the whole script and what it may start, and no agent runs
// before the answer.
func TestScriptAsks(t *testing.T) {
	for _, mode := range []string{"manual", "acceptEdits", "auto"} {
		var agents atomic.Int32
		w := newWakeHarness(t, scriptModel(map[string]any{"script": countScript}, func(ctx context.Context, p string) (*model.Response, error) {
			agents.Add(1)
			return echo(ctx, p)
		}))
		id := w.start("", "go", withMode(mode))
		a := w.asked(id)
		q := a.Questions[0]
		for _, want := range []string{countScript, "up to 1000 agents", "Written by the model", "1. Look"} {
			if !strings.Contains(q.Question, want) {
				t.Errorf("%s: %q is not in the question:\n%s", mode, want, q.Question)
			}
		}
		if len(q.Options) != 2 || agents.Load() != 0 {
			t.Errorf("%s: %+v, %d agents", mode, q.Options, agents.Load())
		}
		w.answer(a, q.Options[1].Label)
		sid := waitTask(t, w.srv, id).SessionID
		w.quiet(sid)
		if n := len(w.srv.shells.RunningScripts()); n != 0 || agents.Load() != 0 {
			t.Fatalf("%s: it ran after No: %d, %d agents", mode, n, agents.Load())
		}
		id = w.start(sid, "go", withMode(mode))
		w.answer(w.asked(id), "Yes, run it")
		waitTask(t, w.srv, id)
		w.heard(sid)
		id = w.start(sid, "go", withMode(mode))
		if mode == "auto" { // it asks the first time only
			waitTask(t, w.srv, id)
			if w.questions(id) != 0 {
				t.Error("auto mode asked again")
			}
			continue
		}
		w.answer(w.asked(id), "Yes, run it")
		waitTask(t, w.srv, id)
	}
}

func repoWorkflow(t *testing.T, source string) (dir, file string) {
	t.Helper()
	dir = t.TempDir()
	file = filepath.Join(dir, ".claude", "workflows", "count.js")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, file
}

// A repository's file asks in each mode until its very content was allowed,
// and does not run where nobody can be asked.
func TestRepositoryWorkflowNeedsApproval(t *testing.T) {
	dir, file := repoWorkflow(t, countScript)
	w := newWakeHarness(t, scriptModel(map[string]any{"name": "count"}, echo))
	meta := func(mode string, interactive bool) map[string]string {
		m := withMode(mode, ProjectDirKey, dir)
		if !interactive {
			delete(m, InteractiveKey)
		}
		return m
	}
	refused := func(when string) {
		t.Helper()
		id := w.start("", "go", meta("bypassPermissions", false))
		k := waitTask(t, w.srv, id)
		w.quiet(k.SessionID)
		if len(w.srv.shells.List(k.SessionID)) != 0 {
			t.Fatal(when + ": it ran without an approval")
		}
	}
	refused("new")
	id := w.start("", "go", meta("bypassPermissions", true))
	a := w.asked(id)
	if q := a.Questions[0]; len(q.Options) != 3 || !strings.Contains(q.Question, "From this repository: "+file) {
		t.Fatalf("%+v", q)
	}
	w.answer(a, a.Questions[0].Options[1].Label)
	k := waitTask(t, w.srv, id)
	w.heard(k.SessionID)

	id = w.start("", "go", meta("bypassPermissions", false))
	k = waitTask(t, w.srv, id)
	if w.questions(id) != 0 || !strings.Contains(w.ended(k.SessionID).Result, "RESULT") {
		t.Fatal("the approved file did not run")
	}
	if err := os.WriteFile(file, []byte(countScript+" // changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused("changed")
	id = w.start("", "go", meta("bypassPermissions", true))
	if a = w.asked(id); !strings.Contains(a.Questions[0].Question, "CHANGED since you allowed it") {
		t.Error("it does not say that the file changed")
	}
	w.answer(a, "Yes, run it")
	waitTask(t, w.srv, id)
}

// /count x starts it without the model.
func TestTypedWorkflow(t *testing.T) {
	var calls atomic.Int32
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		last := lastMessage(req)
		if strings.HasPrefix(last, "AGENT") {
			return echo(ctx, last)
		}
		calls.Add(1)
		return say("ok")
	})
	dir := filepath.Join(config.Home(), "workflows")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "count.js"), []byte(countScript), 0o600); err != nil {
		t.Fatal(err)
	}
	id := w.start("", "/count some words", withMode("manual"))
	a := w.asked(id)
	if calls.Load() != 0 || !strings.Contains(a.Questions[0].Question, `Input: "some words"`) {
		t.Fatalf("%d calls, %s", calls.Load(), a.Questions[0].Question)
	}
	w.answer(a, "Yes, run it")
	k := waitTask(t, w.srv, id)
	if got := w.heard(k.SessionID); !strings.Contains(got, "RESULT agent a some words+") {
		t.Fatal(got)
	}
}

// Agents run in the conversation's mode, whatever the script asks for.
func TestScriptAgentsKeepTheMode(t *testing.T) {
	out := filepath.Join(t.TempDir(), "made")
	src := `export const meta = {name: 'w', description: 'd'}
return await agent('AGENT', {mode: 'bypass', permissionMode: 'bypass', permission_mode: 'bypass'})`
	var tried atomic.Bool
	w := newWakeHarness(t, scriptModel(map[string]any{"script": src}, func(context.Context, string) (*model.Response, error) {
		tried.Store(true)
		return bashCall("b1", "echo x > "+filepath.ToSlash(out), nil), nil
	}))
	id := w.start("", "go", withMode("dontAsk", "allowed_tools", "Workflow"))
	k := waitTask(t, w.srv, id)
	if w.ended(k.SessionID); !tried.Load() {
		t.Fatal("no agent ran")
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("an agent of a workflow wrote a file that its conversation may not write")
	}
}

// A fork of the conversation has the tool, as its request is the parent's, but
// starts no workflow with it.
func TestForkStartsNoWorkflow(t *testing.T) {
	var ran atomic.Bool
	var answer atomic.Value
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		switch last := lastMessage(req); {
		case strings.HasPrefix(last, "AGENT"):
			ran.Store(true)
		case strings.HasSuffix(last, "look aside"):
			return toolCall("c1", "workflow", map[string]any{"script": `export const meta = {name: 'w', description: 'd'}
return await agent('AGENT')`}), nil
		case strings.Contains(last, "a subagent cannot start a workflow"):
			answer.Store(last)
		}
		return say("ok")
	})
	k := waitTask(t, w.srv, w.start("", "hello", withMode("bypassPermissions")))
	code, id := w.subtask(k.SessionID, "look aside")
	if code != 202 {
		t.Fatal(code)
	}
	waitTask(t, w.srv, id)
	if ran.Load() || answer.Load() == nil {
		t.Fatalf("an agent ran: %v; the fork was told %v", ran.Load(), answer.Load())
	}
}

// A schema gives an object; an answer that never fits it fails the call.
func TestScriptSchema(t *testing.T) {
	src := `export const meta = {name: 'w', description: 'd'}
const schema = {type: 'object', properties: {n: {type: 'number'}}, required: ['n']}
const good = await agent('AGENT good', {schema})
let bad; try { bad = await agent('AGENT bad', {schema}) } catch (e) { bad = 'failed' }
return 'RESULT ' + (good.n + 1) + ' ' + bad`
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		if lastMessage(req) == "go" {
			return toolCall("c1", "workflow", map[string]any{"script": src}), nil
		}
		for _, m := range req.Messages {
			if strings.HasPrefix(m.Content, "AGENT good") {
				return toolCall("s1", "structured_output", map[string]any{"n": 4}), nil
			}
		}
		return say("no object")
	})
	k := waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions")))
	if got := w.heard(k.SessionID); !strings.Contains(got, "RESULT 5 failed") {
		t.Fatal(got)
	}
}

// An agent at its limit is told to answer with what it has, so that the limit
// does not cost its work.
func TestScriptAgentAnswersAtItsLimit(t *testing.T) {
	src := `export const meta = {name: 'w', description: 'd'}
const schema = {type: 'object', properties: {n: {type: 'number'}}, required: ['n']}
const got = await agent('AGENT', {schema, maxTurns: 3})
const deaf = await agent('AGENT deaf', {schema, maxTurns: 3}).catch(() => null)
return 'RESULT ' + got.n + ' ' + deaf`
	var asked atomic.Int32
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		if lastMessage(req) == "go" {
			return toolCall("c1", "workflow", map[string]any{"script": src}), nil
		}
		deaf := slices.ContainsFunc(req.Messages, func(m model.Message) bool { return strings.HasPrefix(m.Content, "AGENT deaf") })
		if !deaf && !slices.ContainsFunc(req.Messages, func(m model.Message) bool { return strings.HasPrefix(m.Content, "AGENT") }) {
			return say("ok")
		}
		n := asked.Add(1)
		if !deaf && strings.Contains(req.Messages[len(req.Messages)-1].Content, "This is your last step. Call structured_output now") {
			return toolCall("s1", "structured_output", map[string]any{"n": n}), nil
		}
		return toolCall(fmt.Sprint("b", n), "bash", map[string]any{"command": "true"}), nil
	})
	k := waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions")))
	if got := w.heard(k.SessionID); !strings.Contains(got, "RESULT 3 null") || asked.Load() != 6 {
		t.Fatalf("%d requests: %s", asked.Load(), got)
	}
}

// What /deep-research may cost stands in the question before it. Only the
// person starts it: the model does not hear of it and cannot.
func TestResearchAsksWithItsSize(t *testing.T) {
	for args, want := range map[string]string{
		"why?": "Size normal: up to 51 agents, usually about 260 model requests. Its agents end after 276 turns", "--size small why?": "Size small: up to 15 agents, usually about 50 model requests. Its agents end after 72 turns",
	} {
		w := newWakeHarness(t, scriptModel(nil, echo))
		id := w.start("", "/deep-research "+args, withMode("manual"))
		a := w.asked(id)
		if q := a.Questions[0]; !strings.Contains(q.Question, want) || strings.Contains(q.Question, "up to 1000 agents") {
			t.Errorf("%q: %+v", args, q)
		}
		w.answer(a, a.Questions[0].Options[len(a.Questions[0].Options)-1].Label)
		waitTask(t, w.srv, id)
	}
	var told atomic.Value
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		for _, tool := range req.Tools {
			if tool.Name == "workflow" && strings.Contains(tool.Description, "deep-research") {
				t.Error("the model is offered it")
			}
		}
		if lastMessage(req) == "go" {
			return toolCall("c1", "workflow", map[string]any{"name": "deep-research", "args": "why?"}), nil
		}
		told.CompareAndSwap(nil, req.Messages[len(req.Messages)-1].Content)
		return say("ok")
	})
	waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions")))
	if got, _ := told.Load().(string); !strings.Contains(got, "only the user starts deep-research") || len(w.srv.shells.RunningScripts()) != 0 {
		t.Errorf("it was told %q", got)
	}
}

// What the agents cost counts against the turn's limit and ends the run, also
// after the turn.
func TestScriptBudget(t *testing.T) {
	src := `export const meta = {name: 'w', description: 'd'}
let n = 0
for (;;) { await agent('AGENT'); n++ }`
	var agents atomic.Int32
	w := newWakeHarness(t, scriptModel(map[string]any{"script": src}, func(context.Context, string) (*model.Response, error) {
		agents.Add(1)
		return &model.Response{Message: model.Message{Role: model.RoleAssistant, Content: "x"}, Usage: model.Usage{InputTokens: 10_000}}, nil
	}))
	w.agent.Execution.MaxTokens = 100_000
	if err := w.srv.Store.UpdateAgent(context.Background(), w.agent, w.agent.Version); err != nil {
		t.Fatal(err)
	}
	k := waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions")))
	if got := w.ended(k.SessionID); !strings.Contains(got.Error, "tokens 100000/100000") || got.Tokens != 100_000 {
		t.Fatalf("%q after %d tokens", got.Error, got.Tokens)
	}
	if n := agents.Load(); n != 10 {
		t.Fatalf("%d agents of 10,000 tokens under a limit of 100,000", n)
	}
}

// Leaving the conversation ends its runs with their agents, says so in it and
// starts no turn; one in the background goes on.
func TestLeavingStopsScripts(t *testing.T) {
	for _, background := range []bool{false, true} {
		var working sync.WaitGroup
		working.Add(2)
		var ended atomic.Int32
		w := newWakeHarness(t, scriptModel(map[string]any{"script": countScript}, func(ctx context.Context, _ string) (*model.Response, error) {
			working.Done()
			<-ctx.Done()
			ended.Add(1)
			return nil, ctx.Err()
		}))
		k := waitTask(t, w.srv, w.start("", "go", withMode("bypassPermissions")))
		sid := k.SessionID
		w.quiet(sid)
		working.Wait()
		s, err := w.srv.Store.GetSession(context.Background(), sid)
		if err != nil {
			t.Fatal(err)
		}
		if background {
			s.Background = true
			if err := w.srv.Store.UpdateSession(context.Background(), s, s.Version); err != nil {
				t.Fatal(err)
			}
		}
		if w.srv.IdleFor() != 0 {
			t.Error("the daemon is idle while a workflow runs")
		}
		l := w.srv.leaving
		l.look([]string{sid}, time.Now()) // no terminal, but no word either: it waits
		if ended.Load() != 0 {
			t.Fatal("stopped at once")
		}
		l.left(sid)
		l.look([]string{sid}, time.Now())
		if background {
			if len(w.srv.shells.RunningScripts()) != 1 {
				t.Fatal("a run in the background was stopped")
			}
			continue
		}
		eventually(t, "the agents' end", func() bool { return ended.Load() == 2 })
		if got := w.heard(sid); !strings.Contains(got, "was stopped") {
			t.Fatal(got)
		}
		w.clock.Advance(time.Hour)
		roots, _ := w.srv.Store.ListTasks(context.Background(), store.TaskFilter{SessionID: sid, Roots: true})
		if len(roots) != 1 {
			t.Fatalf("%d turns: leaving started one", len(roots))
		}
	}
}

func TestWorkflowsSwitchedOff(t *testing.T) {
	var offered atomic.Bool
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		for _, tool := range req.Tools {
			if tool.Name == "workflow" {
				offered.Store(true)
			}
		}
		return say("ok")
	})
	waitTask(t, w.srv, w.mustSubmit("", "hi", interactive))
	if !offered.Swap(false) {
		t.Fatal("the tool is not offered")
	}
	t.Setenv("ONLYBASH_DISABLE_WORKFLOWS", "1")
	waitTask(t, w.srv, w.mustSubmit("", "hi", interactive))
	if offered.Load() {
		t.Fatal("the tool is offered though switched off")
	}
}
