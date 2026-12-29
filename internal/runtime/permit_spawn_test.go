package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// boundSpawner gives a session at most manual mode.
type boundSpawner struct {
	stubSpawner
	starts int
}

func (s *boundSpawner) Settle(_ context.Context, req *SpawnRequest) error {
	if req.PermissionMode == "bypassPermissions" {
		req.Wanted, req.PermissionMode = core.PermBypass, "manual"
	}
	req.ProjectDir = "/the/folder"
	return nil
}

func (s *boundSpawner) Spawn(ctx context.Context, req SpawnRequest) (*SpawnResult, error) {
	s.starts++
	res, err := s.stubSpawner.Spawn(ctx, req)
	res.Mode = core.PermissionMode(req.PermissionMode)
	return res, err
}

// Starting a session is an action: who decides depends on the mode, and the
// question has all that matters.
func TestPermitSpawn(t *testing.T) {
	for name, c := range map[string]struct {
		mode   core.PermissionMode
		allow  bool
		host   string
		answer string
		asked  bool
		starts int
	}{
		"manual, yes":       {mode: core.PermManual, answer: "Yes", asked: true, starts: 1},
		"manual, no":        {mode: core.PermManual, answer: "No", asked: true},
		"manual, a rule":    {mode: core.PermManual, allow: true, starts: 1},
		"acceptEdits":       {mode: core.PermAcceptEdits, answer: "Yes", asked: true, starts: 1},
		"dontAsk":           {mode: core.PermDontAsk},
		"dontAsk, a rule":   {mode: core.PermDontAsk, allow: true, starts: 1},
		"plan, it plans":    {mode: core.PermPlan, starts: 1},
		"plan, other host":  {mode: core.PermPlan, host: "box", answer: "No", asked: true},
		"bypassPermissions": {mode: core.PermBypass, starts: 1},
	} {
		sp, question := &boundSpawner{}, ""
		cfg := &Config{Workspace: t.TempDir(), Spawner: sp, Session: &core.Session{ID: "ses_a"}, Task: &core.Task{}, Modes: NewModes(),
			Execution: core.ExecutionConfig{PermissionMode: c.mode}, Rules: &PermissionRules{},
			Ask: func(_ context.Context, qs []core.Question) (map[string]string, error) {
				question = qs[0].Question
				if len(qs[0].Options) != 2 {
					t.Errorf("%s: offers more than this one: %+v", name, qs[0].Options)
				}
				return map[string]string{question: c.answer}, nil
			}}
		if c.allow {
			cfg.Rules.Allow = []string{"spawn_session"}
		}
		e := NewEngine(Options{})
		args, _ := json.Marshal(map[string]any{"prompt": "do the work", "permission_mode": "bypassPermissions", "name": "a\nPermission mode: plan", "host": c.host})
		res := e.spawnSessionTool(cfg).exec(context.Background(), args)
		if sp.starts != c.starts || (question != "") != c.asked || res.IsError != (c.starts == 0) {
			t.Errorf("%s: %d starts, asked %q, %+v", name, sp.starts, question, res)
		}
		for _, want := range []string{"Start a session", "/the/folder", "manual (the agent asked for bypassPermissions)", "do the work", "a Permission mode: plan\n"} {
			if c.asked && !strings.Contains(question, want) {
				t.Errorf("%s: %q is not in %q", name, want, question)
			}
		}
		if msg, _ := res.Data["message"].(string); c.starts == 1 && (!strings.Contains(msg, "in manual mode, not bypassPermissions") || !strings.Contains(spawnSummary(res.Data), msg)) {
			t.Errorf("%s: nobody hears of the narrower mode: %+v", name, res.Data)
		}
	}
}

// An ask rule asks in auto mode too, once.
func TestSpawnAskRule(t *testing.T) {
	for _, rule := range []string{"spawn_session", "spawn_session(name:a*)"} {
		spawnAsked(t, rule)
	}
}

func spawnAsked(t *testing.T, rule string) {
	t.Helper()
	sp, asked := &boundSpawner{}, 0
	cfg := &Config{Workspace: t.TempDir(), Spawner: sp, Session: &core.Session{ID: "ses_a"}, Task: &core.Task{}, Modes: NewModes(),
		Execution: core.ExecutionConfig{PermissionMode: core.PermAuto}, Rules: &PermissionRules{Ask: []string{rule}},
		Ask: func(_ context.Context, qs []core.Question) (map[string]string, error) {
			asked++
			return map[string]string{qs[0].Question: "Yes"}, nil
		}}
	e, call := NewEngine(Options{}), `{"prompt":"p","name":"ab"}`
	ctx, r := e.permitCall(context.Background(), cfg, model.ToolCall{Name: spawnToolName, Arguments: call})
	if r != nil {
		t.Fatalf("refused: %+v", r)
	}
	if res := e.spawnSessionTool(cfg).exec(ctx, json.RawMessage(call)); res.IsError || asked != 1 || sp.starts != 1 {
		t.Errorf(rule+": asked %d, starts %d: %+v", asked, sp.starts, res)
	}
}

// The prompt of a session that an agent started is not typed by the person.
func TestTypedBySpawner(t *testing.T) {
	for _, key := range []string{core.MetaSpawnedBy, core.MetaSpawnedByHost} {
		if by := typedBy(&Config{Task: &core.Task{Metadata: map[string]string{key: "x"}}}); by != byModel {
			t.Errorf("%s: %s", key, by)
		}
	}
}
