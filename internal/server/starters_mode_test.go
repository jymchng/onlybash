package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/ctlsock"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A conversation that an agent's command began runs in the mode it was given,
// but it speaks to others in no looser mode than its starter, through any number
// of steps, until a person writes in it.
func TestABegunConversationSpeaksAsItsStarter(t *testing.T) {
	ctx := context.Background()
	w := newWakeHarness(t, func(context.Context, model.Request) (*model.Response, error) { return say("ok") })
	who, why := "", ""
	w.srv.API.SetPersonCheck(func(*http.Request) string { return why })
	w.speakFor(&who)
	ctl := &controlSockets{srv: w.srv}
	post := func(path string, body map[string]any) (int, string) {
		t.Helper()
		b, _ := json.Marshal(body)
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(string(b))))
		return rec.Code, rec.Body.String()
	}
	// asks sends a prompt, in bypass mode, from a command of from, "" for the
	// person, to a conversation, "" for a new one.
	asks := func(from, to string) *core.Task {
		t.Helper()
		if who, why = from, ""; from != "" {
			why = fromCommand
		}
		defer func() { why = "" }()
		code, body := post("/v1/agents/"+w.agent.ID+"/tasks", map[string]any{"input": "go", "session_id": to, "metadata": map[string]string{InteractiveKey: "true"},
			"execution": map[string]string{"permission_mode": "bypassPermissions"}})
		var ref struct {
			TaskID string `json:"task_id"`
		}
		_ = json.Unmarshal([]byte(body), &ref)
		if code != http.StatusAccepted {
			t.Fatalf("%d %s", code, body)
		}
		k := waitTask(t, w.srv, ref.TaskID)
		w.quiet(k.SessionID)
		time.Sleep(3 * time.Millisecond) // the order of turns is by milliseconds
		return k
	}
	mode := func(k *core.Task) core.PermissionMode {
		return runPermissionMode(w.srv.executor, k, &core.Session{ID: k.SessionID})
	}
	narrow, loose := asks("", "").SessionID, asks("", "").SessionID
	for id, m := range map[string]core.PermissionMode{narrow: core.PermDontAsk, loose: core.PermBypass} {
		if err := w.srv.modes.Set(id, m); err != nil {
			t.Fatal(err)
		}
	}
	// speaks checks what a command and send_message of a conversation get in the
	// person's loose one.
	speaks := func(name, from string, want core.PermissionMode) {
		t.Helper()
		if got := mode(asks(from, loose)); got != want {
			t.Errorf("%s has a prompt run in %s, want %s", name, got, want)
		}
		asks("", loose) // the person goes on there
		resp := ctl.send(context.WithValue(ctx, speakerKey{}, speaker{why: fromCommand, session: from}), loose, ctlsock.Request{Op: "send", Message: "go"})
		if got := mode(waitTask(t, w.srv, resp.TaskID)); got != want {
			t.Errorf("%s has a message run in %s, want %s", name, got, want)
		}
		w.quiet(loose)
		asks("", loose)
		m := w.srv.executor.speaksFor(ctx, from)
		d, err := m.Send(ctx, loose, "go")
		if err != nil {
			t.Fatal(err)
		}
		if got := mode(waitTask(t, w.srv, d.TaskID)); got != want {
			t.Errorf("%s has send_message start %s, want %s", name, got, want)
		}
		w.quiet(loose)
		asks("", loose)
	}
	one := asks(narrow, "")
	two := asks(one.SessionID, "")
	for name, k := range map[string]*core.Task{"the first": one, "the second": two} {
		if got := mode(k); got != core.PermBypass {
			t.Errorf("%s conversation runs in %s itself", name, got)
		}
	}
	speaks("one step", one.SessionID, core.PermDontAsk)
	speaks("two steps", two.SessionID, core.PermDontAsk)

	m := w.srv.executor.speaksFor(ctx, two.SessionID)
	res, err := (&spawner{exec: w.srv.executor, task: m.task, session: m.session}).Spawn(ctx, runtime.SpawnRequest{Prompt: "go", PermissionMode: "bypassPermissions", ProjectDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if k := waitTask(t, w.srv, res.TaskID); mode(k) != core.PermBypass {
		t.Errorf("the spawned one runs in %s itself", mode(k))
	}
	w.quiet(res.SessionID)
	speaks("one that spawn_session began", res.SessionID, core.PermDontAsk)

	// A turn of a schedule or a reminder is not the person's word.
	if err := w.srv.Store.CreateTask(ctx, &core.Task{ID: core.NewID(core.PrefixTask), AgentID: w.agent.ID, SessionID: two.SessionID, State: core.TaskCompleted, Input: "in", Execution: two.Execution,
		CreatedAt: core.Now(), Version: 1, Metadata: map[string]string{core.MetaSchedule: "sch_x", "message_from": "sch_x"}}); err != nil {
		t.Fatal(err)
	}
	speaks("after a scheduled turn", two.SessionID, core.PermDontAsk)

	// What another agent began is no way round either.
	other := asks(loose, "").SessionID
	speaks("one that a loose conversation began", other, core.PermBypass)
	who, why = narrow, fromCommand
	for path, body := range map[string]map[string]any{"messages": {"text": "go"}, "subtasks": {"task": "go"}} {
		if code, got := post("/v1/sessions/"+other+"/"+path, body); code != http.StatusForbidden || !strings.Contains(got, "looser_mode") {
			t.Errorf("%s: %d %s", path, code, got)
		}
	}
	why = ""
	asks(narrow, other)
	speaks("one that a strict agent wrote to", other, core.PermDontAsk)

	asks("", two.SessionID)
	speaks("one in which the person wrote", two.SessionID, core.PermBypass)

	who, why = narrow, fromCommand
	code, got := post("/v1/remote/spawn", map[string]any{"prompt": "go", "permission_mode": "bypassPermissions", "workspace": map[string]string{"dir": t.TempDir()},
		"origin": map[string]string{"host": "elsewhere", "session_id": "ses_x"}})
	why = ""
	var there runtime.SpawnResult
	if _ = json.Unmarshal([]byte(got), &there); code != http.StatusCreated {
		t.Fatalf("%d %s", code, got)
	}
	waitTask(t, w.srv, there.TaskID)
	w.quiet(there.SessionID)
	speaks("one that a program began as another computer", there.SessionID, core.PermDontAsk)
}
