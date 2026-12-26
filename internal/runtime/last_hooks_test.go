package runtime_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/teamtask"
)

// Card #436: hooks answer an MCP server's question, or change the person's
// answer. Each kind is told what the other did.
func TestElicitationHooks(t *testing.T) {
	block := hooks.Outcome{Decision: hooks.Block, Reason: "secret reason"}
	accept := func(branch string) hooks.Outcome {
		return hooks.Outcome{Action: "accept", Content: map[string]any{"branch": branch}}
	}
	for name, c := range map[string]struct {
		ask, result *hooks.Outcome
		person      string // "" for nobody
		told, model string
		resultRuns  bool
	}{
		"answered":           {ask: ptr(accept("dev")), person: "main", told: `{"action":"accept","content":{"branch":"dev"}}`},
		"nobody there":       {ask: ptr(accept("dev")), told: `{"action":"accept","content":{"branch":"dev"}}`},
		"declined":           {ask: &block, person: "main", told: `{"action":"decline"}`, model: "hook the user configured declined"},
		"cancelled":          {ask: &hooks.Outcome{Action: "cancel"}, person: "main", told: `{"action":"cancel"}`, model: "hook the user configured cancelled"},
		"left to the person": {ask: &hooks.Outcome{}, result: &hooks.Outcome{}, person: "main", told: `{"action":"accept","content":{"branch":"main"}}`, resultRuns: true},
		"left to nobody":     {ask: &hooks.Outcome{}, result: &block, told: `{"action":"decline"}`, model: "Nobody can answer"},
		"changed":            {result: ptr(accept("x-main")), person: "main", told: `{"action":"accept","content":{"branch":"x-main"}}`, resultRuns: true},
		"answer blocked":     {result: &block, person: "main", told: `{"action":"decline"}`, resultRuns: true},
		"a no made a yes":    {result: ptr(accept("dev")), person: "no", told: `{"action":"accept","content":{"branch":"dev"}}`, resultRuns: true},
	} {
		t.Run(name, func(t *testing.T) {
			run := newTestRun(t, toolTurn(call("c1", "mcp__git__t", map[string]any{})), textTurn("ok", model.Usage{}))
			var told string
			run.cfg.ExternalTools = []runtime.ExternalTool{askingToolWith(t, `{"message":"Which?","elicitationId":"e1","requestedSchema":{"required":["branch"],"properties":{"branch":{"type":"string"}}}}`, &told)}
			h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{}}
			for event, out := range map[string]*hooks.Outcome{hooks.Elicitation: c.ask, hooks.ElicitationResult: c.result} {
				if out != nil {
					h.on[event] = says(*out)
				}
			}
			run.cfg.Hooks = h
			shown := 0
			if c.person != "" {
				run.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
					if shown++; c.person == "no" {
						return nil, runtime.ErrDeclined
					}
					return map[string]string{qs[0].Question: c.person}, nil
				}
			}
			if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
				t.Fatal(err)
			}
			msgs := run.script.requests[len(run.script.requests)-1].Messages
			last := msgs[len(msgs)-1].Content
			if told != c.told || !strings.Contains(last, c.model) || strings.Contains(last, "secret") {
				t.Errorf("the server got %s, the model %s", told, last)
			}
			if asked := c.person != "" && (c.ask == nil || c.ask.Decision == "" && c.ask.Action == ""); (shown == 1) != asked {
				t.Errorf("the person was asked %d times", shown)
			}
			if (h.count(hooks.ElicitationResult) == 1) != c.resultRuns {
				t.Errorf("%d result hooks", h.count(hooks.ElicitationResult))
			}
			for _, r := range h.reqs {
				in, _ := json.Marshal(r.More)
				want := `"requested_schema":{"properties":{"branch":{"type":"string"}},"required":["branch"]}`
				switch {
				case r.Event == hooks.Elicitation:
					want += `|"message":"Which?"`
				case c.person == "no":
					want = `"action":"decline"`
				default:
					want = `"action":"accept"|"content":{"branch":"main"}`
				}
				for _, w := range strings.Split(want+`|"mcp_server_name":"git"|"mode":"form"|"elicitation_id":"e1"`, "|") {
					if r.Kind != "git" || !strings.Contains(string(in), w) {
						t.Errorf("%s: %s has no %s", r.Event, in, w)
					}
				}
			}
		})
	}
}

func ptr(o hooks.Outcome) *hooks.Outcome { return &o }

// The link that a hook agrees to is not shown, so that nobody opens it.
func TestElicitationHookOnALink(t *testing.T) {
	run := newTestRun(t, toolTurn(call("c1", "mcp__git__t", map[string]any{})), textTurn("ok", model.Usage{}))
	var told string
	run.cfg.ExternalTools = []runtime.ExternalTool{askingToolWith(t, `{"mode":"url","message":"Sign in.","elicitationId":"1","url":"https://example.com/a?b=c"}`, &told)}
	h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.Elicitation: says(hooks.Outcome{Action: "accept"})}}
	run.cfg.Hooks = h
	run.cfg.Ask = func(context.Context, []core.Question) (map[string]string, error) {
		t.Error("the person was asked")
		return nil, runtime.ErrDeclined
	}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if more := h.reqs[0].More; told != `{"action":"accept"}` || more["mode"] != "url" || more["url"] != "https://example.com/a?b=c" || more["requested_schema"] != nil {
		t.Errorf("%s %v", told, more)
	}
}

// A teammate that is about to go idle is kept working by a TeammateIdle hook,
// or let go all the same. Nobody else has the event.
func TestTeammateIdleHook(t *testing.T) {
	for name, c := range map[string]struct {
		mate     bool
		out      hooks.Outcome
		requests int
	}{
		"blocked":          {true, hooks.Outcome{Decision: hooks.Block, Reason: "build it"}, 2},
		"passes":           {true, hooks.Outcome{}, 1},
		"stop":             {true, hooks.Outcome{Decision: hooks.Block, Reason: "build it", Stop: true, StopReason: "enough"}, 1},
		"a plain subagent": {false, hooks.Outcome{Decision: hooks.Block, Reason: "build it"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			ran := 0
			h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.TeammateIdle: func(hooks.Request) hooks.Outcome {
				if ran++; ran > 1 {
					return hooks.Outcome{}
				}
				return c.out
			}}}
			tr := newTestRun(t, done(), done())
			tr.cfg.Hooks, tr.cfg.Task.ParentTaskID = h, "tsk_parent"
			tr.cfg.Team = &runtime.Team{Tasks: teamtask.New(t.TempDir()).Of("ses_1"), Name: "session-ses_1", Me: "ann", Mate: c.mate}
			if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
				t.Fatal(err)
			}
			if len(tr.script.requests) != c.requests || (ran > 0) != c.mate {
				t.Fatalf("%d requests, ran %d times", len(tr.script.requests), ran)
			}
			if c.mate && (h.reqs[0].More["teammate_name"] != "ann" || h.reqs[0].More["team_name"] != "session-ses_1") {
				t.Errorf("%+v", h.reqs[0].More)
			}
			if name == "blocked" && !strings.Contains(lastUser(tr.script.requests[1]), "A TeammateIdle hook the user configured says the work is not finished:\nbuild it") {
				t.Errorf("%q", lastUser(tr.script.requests[1]))
			}
		})
	}
}

// UserPromptSubmit hears of the pictures sent with the prompt, and where each
// is kept.
func TestPromptHookAttachments(t *testing.T) {
	for _, pictures := range []int{0, 1} {
		h := &fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.UserPromptSubmit: says(hooks.Outcome{})}}
		tr := newTestRun(t, done())
		tr.cfg.Hooks = h
		state := filepath.Dir(filepath.Dir(tr.cfg.TranscriptPath))
		if pictures > 0 {
			ref, err := runtime.KeepImage(state, writePNG(t, filepath.Join(t.TempDir(), "a.png"), 20, 10))
			if err != nil {
				t.Fatal(err)
			}
			tr.cfg.Images = []runtime.ImageRef{ref}
		}
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		in, _ := json.Marshal(h.reqs[0].More["attachments"])
		var list []map[string]string
		_ = json.Unmarshal(in, &list)
		if len(list) != pictures {
			t.Fatalf("%d pictures: %+v", pictures, h.reqs[0].More)
		}
		for _, a := range list {
			if _, err := os.Stat(a["file_path"]); err != nil || a["type"] != "image" || a["media_type"] != "image/png" {
				t.Error(fmt.Sprint(a), err)
			}
		}
	}
}
