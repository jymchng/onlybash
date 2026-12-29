package server

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func TestTypedByPerson(t *testing.T) {
	if !typedByPerson(&core.Task{Metadata: map[string]string{InteractiveKey: "true"}}) {
		t.Error("a typed prompt")
	}
	for _, k := range []string{"message_from", core.MetaWake, core.MetaSchedule, core.MetaWorkflowRunID, SpawnedBySessionKey, "spawned_by_host", core.MetaFromProgram} {
		if typedByPerson(&core.Task{Metadata: map[string]string{k: "x"}}) {
			t.Errorf("a turn with %s counts as the person's", k)
		}
	}
	if typedByPerson(&core.Task{ParentTaskID: "tsk_1"}) {
		t.Error("a subagent's task counts as the person's")
	}
	for input, tells := range map[string]bool{"/ship": true, "/steward 7 +bot": true, "/ship stop": false, "/steward terms": false, "/shipment": false, "say /ship": false} {
		if s := personWrote(&core.Task{Input: input}); !strings.HasPrefix(s, input) || strings.Contains(s, "comment on it") != tells || strings.Contains(s, "not to merge") != tells {
			t.Errorf("%s: %q", input, s)
		}
	}
	if s := personWrote(&core.Task{Input: "x", Metadata: map[string]string{runtime.PipedInputKey: "true"}}); !strings.Contains(s, "authorizes nothing") {
		t.Errorf("piped text: %q", s)
	}
}

func TestJudgeModelChoice(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	for own, want := range map[string][]string{
		"claude-opus-5-6": {judgeModel, "claude-opus-5-6"}, judgeModel: {judgeModel}, "claude-sonnet-4-6": {"claude-sonnet-4-6"},
		"gpt-x": {"gpt-x"}, "": {""},
	} {
		if got := judgeModels(&core.Task{}, own); !slices.Equal(got, want) {
			t.Errorf("%q: %v", own, got)
		}
	}
	t.Setenv(envvar.AutoModeModel, "mine")
	if got := judgeModels(&core.Task{}, "claude-opus-5-6"); !slices.Equal(got, []string{"mine"}) {
		t.Errorf("the variable: %v", got)
	}
}

// The daemon gives every run a judge. One that starts later knows from the
// store what the person wrote before, and what others wrote is left out.
func TestTheDaemonJudges(t *testing.T) {
	args, _ := json.Marshal(map[string]any{"command": "./ob-not-there.sh"})
	srv, exec := executorHarness(t, []model.FakeTurn{{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: string(args)}}}, {Text: "ok"}})
	_, task := seedAgentAndTask(t, srv, "now this")
	ctx := context.Background()
	if err := exec.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	waitTask(t, srv, task.ID)
	checks := 0
	evs, _ := srv.Store.ListEvents(ctx, task.ID, 0, 0)
	for _, ev := range evs {
		if ev.Type == "auto_mode.check" && ev.Data["decision"] == "allow" {
			checks++
		}
	}
	if checks != 1 {
		t.Fatalf("%d checks", checks)
	}
	done, err := srv.Store.GetTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := &core.Task{ID: "tsk_next", SessionID: done.SessionID, Metadata: map[string]string{"message_from": "ses_x"}}
	j := exec.autoJudge(ctx, next, &core.Agent{Model: "m"}, &config.PermissionSettings{}, done.SessionID, nil)
	if got := j.Earlier(done.SessionID, time.Now()); j.Typed || !slices.Equal(got, []string{"now this"}) {
		t.Fatalf("typed %v, earlier %q", j.Typed, got)
	}
}
