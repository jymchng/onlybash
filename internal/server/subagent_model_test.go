package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// Which model a subagent runs on, in the order of
// https://code.claude.com/docs/en/sub-agents.md#choose-a-model: the call, the
// agent file (inherit too), the variable, the parent; FORCE goes before all.
func TestSubagentModelOfTheCall(t *testing.T) {
	for name, c := range map[string]struct {
		agent, call, env, force string
		skill                   *skills.Skill
		want                    string
		warns                   bool
	}{
		"nothing named":           {agent: "new", want: "claude-opus-4-7"},
		"an id":                   {agent: "new", call: "claude-haiku-5", want: "claude-haiku-5"},
		"an alias":                {agent: "new", call: "haiku", want: "claude-haiku-5"},
		"the parent's own family": {agent: "new", call: "opus", want: "claude-opus-4-7"},
		"another version by id":   {agent: "new", call: "claude-opus-5-5", want: "claude-opus-5-5"},
		"before the variable":     {agent: "new", call: "haiku", env: "claude-sonnet-5", want: "claude-haiku-5"},
		"before the file":         {agent: "sonnet-file", call: "haiku", want: "claude-haiku-5"},
		"inherit":                 {agent: "sonnet-file", call: "inherit", env: "claude-haiku-5", want: "claude-opus-4-7"},
		"the file's":              {agent: "sonnet-file", env: "claude-haiku-5", want: "claude-sonnet-5"},
		"a file that inherits":    {agent: "inherit-file", env: "claude-haiku-5", want: "claude-opus-4-7"},
		"a file without a model":  {agent: "plain-file", env: "claude-haiku-5", want: "claude-haiku-5"},
		"the variable: inherit":   {agent: "plain-file", env: "inherit", want: "claude-opus-4-7"},
		"Explore":                 {agent: "Explore", call: "haiku", want: "claude-haiku-5"},
		"a person's own agent":    {agent: "mine", call: "haiku", env: "claude-sonnet-5", want: "claude-haiku-5"},
		"not in availableModels":  {agent: "new", call: "claude-fable-5", want: "claude-opus-4-7", warns: true},
		"not allowed, a variable": {agent: "new", call: "claude-fable-5", env: "claude-haiku-5", want: "claude-haiku-5", warns: true},
		"forced":                  {agent: "sonnet-file", call: "claude-opus-5-5", env: "claude-haiku-5", force: "1", want: "claude-haiku-5"},
		"forced, Explore":         {agent: "Explore", env: "claude-haiku-5", force: "1", want: "claude-haiku-5"},
		"forced, own agent":       {agent: "mine", env: "claude-haiku-5", force: "1", want: "claude-haiku-5"},
		"forced, a skill":         {agent: "new", env: "claude-haiku-5", force: "1", skill: &skills.Skill{Name: "s", Model: "claude-sonnet-5"}, want: "claude-haiku-5"},
		"forced on the parent's":  {agent: "sonnet-file", call: "haiku", force: "1", want: "claude-opus-4-7"},
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			asked := ""
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Model string }
				_ = json.NewDecoder(r.Body).Decode(&req)
				mu.Lock()
				asked = req.Model
				mu.Unlock()
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
			}))
			defer api.Close()
			h := newDefsHarness(t)
			h.settings(`{"provider":"gw","availableModels":["claude-opus-*","claude-haiku-*","claude-sonnet-*"],"providers":{"gw":{"api":"openai","auth":"none","baseUrl":"` + api.URL + `/v1","discoverModels":false,"models":["claude-opus-4-7","claude-opus-5-5","claude-haiku-5","claude-sonnet-5","claude-fable-5"]}}}`)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.DataDir = t.TempDir()
			if h.srv, err = New(context.Background(), cfg, Options{Version: "test", LocalProjects: true}); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = h.srv.Close() }()
			seedAgentAndTask(t, h.srv, "go")
			h.agent("sonnet-file", "model: sonnet\n")
			h.agent("inherit-file", "model: inherit\n")
			h.agent("plain-file", "")
			t.Setenv("ONLYBASH_SUBAGENT_MODEL", c.env)
			t.Setenv(envvar.SubagentModelForce, c.force)
			ctx := context.Background()
			parent, err := h.srv.Store.GetAgent(ctx, h.parent.AgentID)
			if err != nil {
				t.Fatal(err)
			}
			parent.Model, parent.Provider = "claude-opus-4-7", "gw"
			if err := h.srv.Store.UpdateAgent(ctx, parent, parent.Version); err != nil {
				t.Fatal(err)
			}
			mine := *parent
			mine.ID, mine.Name, mine.Model, mine.Labels = "agt_mine", "mine", "claude-sonnet-5", nil
			if err := h.srv.Store.CreateAgent(ctx, &mine); err != nil {
				t.Fatal(err)
			}
			d := &delegator{exec: h.srv.executor, parent: h.parent}
			if _, err := d.Delegate(runtime.WithDelegationOptions(ctx, runtime.DelegationOptions{Model: c.call, Skill: c.skill}), c.agent, "work"); err != nil {
				t.Fatal(err)
			}
			started := parentEvents(t, h.srv, h.parent.ID, "subagent.started")[0].Data
			mu.Lock()
			defer mu.Unlock()
			if asked != c.want || started["model"] != c.want {
				t.Errorf("asked %s, said %v, want %s", asked, started["model"], c.want)
			}
			if (started["warnings"] != nil) != c.warns {
				t.Errorf("warnings: %v", started["warnings"])
			}
			task, err := h.srv.Store.GetTask(ctx, started["child_task_id"].(string))
			if err != nil || task.Metadata["model"] != c.want {
				t.Errorf("the task names %q, %v", task.Metadata["model"], err)
			}
			// What goes on later finds the model on the agent's record.
			if ag, _ := h.srv.Store.GetAgent(ctx, task.AgentID); ag.Model != c.want || !strings.EqualFold(ag.Name, c.agent) {
				t.Errorf("recorded: %s on %s", ag.Name, ag.Model)
			}
			if ag, _ := h.srv.Store.GetAgent(ctx, "agt_mine"); ag.Model != "claude-sonnet-5" {
				t.Errorf("the person's own agent was changed: %s", ag.Model)
			}
		})
	}
}

// A workflow's agent runs at another provider only when the person named that
// model in agentModels; an id in the script stays with the conversation's.
func TestScriptModelAndProvider(t *testing.T) {
	for name, c := range map[string]struct{ call, provider, want string }{
		"an entry of agentModels":        {"cheap", "other", "small"},
		"a plain id":                     {"claude-haiku-5", "gw", "claude-haiku-5"},
		"an id that only the other has":  {"small", "gw", "claude-opus-4-7"},
		"the other's name in the script": {"other/small", "gw", "claude-opus-4-7"},
	} {
		t.Run(name, func(t *testing.T) {
			var mu sync.Mutex
			var asked []string
			serve := func(provider string) string {
				api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var req struct{ Model string }
					_ = json.NewDecoder(r.Body).Decode(&req)
					mu.Lock()
					asked = append(asked, provider+" "+req.Model)
					mu.Unlock()
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
				}))
				t.Cleanup(api.Close)
				return `"` + provider + `":{"api":"openai","auth":"none","discoverModels":false,"baseUrl":"` + api.URL + `/v1","models":`
			}
			h := newDefsHarness(t)
			h.settings(`{"provider":"gw","agentModels":{"cheap":"other/small"},"providers":{` +
				serve("gw") + `["claude-opus-4-7","claude-haiku-5"]},` + serve("other") + `["small"]}}}`)
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			cfg.DataDir = t.TempDir()
			if h.srv, err = New(context.Background(), cfg, Options{Version: "test", LocalProjects: true}); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = h.srv.Close() }()
			seedAgentAndTask(t, h.srv, "go")
			ctx := context.Background()
			parent, err := h.srv.Store.GetAgent(ctx, h.parent.AgentID)
			if err != nil {
				t.Fatal(err)
			}
			parent.Model, parent.Provider = "claude-opus-4-7", "gw"
			if err := h.srv.Store.UpdateAgent(ctx, parent, parent.Version); err != nil {
				t.Fatal(err)
			}
			d := &delegator{exec: h.srv.executor, parent: h.parent}
			_, err = d.Delegate(runtime.WithDelegationOptions(ctx, runtime.DelegationOptions{Model: c.call, Script: "w"}), "new", "work")
			mu.Lock()
			defer mu.Unlock()
			if len(asked) != 1 || asked[0] != c.provider+" "+c.want {
				t.Errorf("asked %q, want %s %s (%v)", asked, c.provider, c.want, err)
			}
		})
	}
}

// A subagent of a subagent runs on that one's model.
func TestModelOfTheCallIsHandedDown(t *testing.T) {
	h := newDefsHarness(t, model.FakeTurn{Text: "done"}, model.FakeTurn{Text: "done"})
	h.settings(`{"agentModels":{"cheap":"small"}}`)
	d := &delegator{exec: h.srv.executor, parent: h.parent}
	if _, err := d.Delegate(runtime.WithDelegationOptions(context.Background(), runtime.DelegationOptions{Model: "cheap"}), "a", "work"); err != nil {
		t.Fatal(err)
	}
	id := parentEvents(t, h.srv, h.parent.ID, "subagent.started")[0].Data["child_task_id"].(string)
	child, err := h.srv.Store.GetTask(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if _, ag, _ := h.run(child, "b"); ag.Model != "small" {
		t.Errorf("the grandchild runs on %s", ag.Model)
	}
}

// How many subagents of a conversation run at once is limited, as in
// https://code.claude.com/docs/en/sub-agents.md#concurrent-subagent-limit.
func TestConcurrentSubagentLimit(t *testing.T) {
	h := newDefsHarness(t)
	ctx := context.Background()
	e := h.srv.executor
	t.Setenv(envvar.MaxSubagents, "2")
	h.parent.SessionID = "ses_main"
	if err := h.srv.Store.UpdateTask(ctx, h.parent, h.parent.Version); err != nil {
		t.Fatal(err)
	}
	nested := &core.Task{ID: "tsk_nested", ParentTaskID: h.parent.ID, SessionID: "ses_nested"}
	script := &core.Task{ID: "tsk_script", ParentTaskID: h.parent.ID, SessionID: "ses_script", Metadata: map[string]string{scriptKey: "w"}}
	other := &core.Task{ID: "tsk_other", SessionID: "ses_other"}
	place := func(of *core.Task, ok bool) func() {
		t.Helper()
		leave, err := (&delegator{exec: e, parent: of}).Place(ctx)
		if (err == nil) != ok {
			t.Fatalf("a place for %s: %v", of.ID, err)
		}
		if err != nil && (!strings.Contains(err.Error(), "Concurrent subagent limit reached") || !strings.Contains(err.Error(), "2 ")) {
			t.Fatal(err)
		}
		return leave
	}
	first := place(h.parent, true)
	second := place(nested, true) // one conversation
	place(h.parent, false)
	place(nested, false)
	place(other, true)
	place(script, true) // workflows do not count
	place(script, true)
	second()
	third := place(h.parent, true)
	// /subtask counts, and is not held back.
	forked := e.place("ses_main", 0)
	third()
	place(h.parent, false)
	forked()
	first()
	place(h.parent, true)
	if e.places["ses_main"] != 1 {
		t.Errorf("places: %v", e.places)
	}

	for v, want := range map[string]int{"": 0, "0": 0, "-3": 0, "many": 0, "7": 7} {
		t.Setenv(envvar.MaxSubagents, v)
		if want == 0 {
			want = subagentsFor(totalMemory())
		}
		if got := maxSubagents(); got != want {
			t.Errorf("%q: %d, want %d", v, got, want)
		}
	}
	for gb, want := range map[uint64]int{0: 64, 2: 32, 4: 32, 8: 64} {
		if got := subagentsFor(gb << 30); got != want {
			t.Errorf("%d GB: %d, want %d", gb, got, want)
		}
	}
	if m := totalMemory(); m < 64<<20 {
		t.Errorf("this machine has %d bytes of memory", m)
	}
}

// A subagent that runs holds its place until it has ended; one that a message
// resumes holds one too, and a teammate none.
func TestPlacesOfRunningSubagents(t *testing.T) {
	h := newDefsHarness(t)
	held := -1
	look := func(context.Context, model.Request) (*model.Response, error) {
		h.srv.executor.mu.Lock()
		defer h.srv.executor.mu.Unlock()
		held = 0
		for _, n := range h.srv.executor.places {
			held += n
		}
		return say("done")
	}
	h.srv.Provider = &fnProvider{fn: look}
	h.parent.SessionID = "ses_main"
	if err := h.srv.Store.UpdateTask(context.Background(), h.parent, h.parent.Version); err != nil {
		t.Fatal(err)
	}
	task, ag, _ := h.run(h.parent, "worker")
	if held != 1 {
		t.Errorf("a subagent at work holds %d places", held)
	}
	held = -1
	r := &recipient{Recipient: runtime.Recipient{Name: "worker", SessionID: task.SessionID}, agentID: ag.ID, last: task}
	if _, err := h.srv.executor.startMessageTurn(context.Background(), r, "more", "ses_x"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); h.srv.executor.Active() > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if held != 1 {
		t.Errorf("a resumed one holds %d places", held)
	}
	if n := len(h.srv.executor.places); n != 0 {
		t.Errorf("%d are still held", n)
	}
}

// Ultracode asks for large runs: no subagent is refused then, and those at
// work still count for the turn after it.
func TestNoLimitWithUltracode(t *testing.T) {
	h := newDefsHarness(t)
	t.Setenv(envvar.MaxSubagents, "1")
	h.parent.SessionID = "ses_ultra"
	h.parent.Metadata = map[string]string{runtime.UltracodeKey: "true"}
	d := &delegator{exec: h.srv.executor, parent: h.parent}
	for i := range 3 {
		if _, err := d.Place(context.Background()); err != nil {
			t.Fatalf("subagent %d: %v", i+1, err)
		}
	}
	h.parent.Metadata = nil
	if _, err := d.Place(context.Background()); err == nil {
		t.Fatal("three are at work, one is allowed")
	}
}
