package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/hooks"
)

func (h *hookHarness) hooks(events map[string]string) {
	doc := map[string]any{}
	for ev, cmd := range events {
		doc[ev] = []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": cmd}}}}
	}
	data, _ := json.Marshal(map[string]any{"hooks": doc})
	h.write(h.shared(), string(data))
	h.approve()
}

func (h *hookHarness) patch(session, body string) (int, string) {
	h.t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("PATCH", "/v1/sessions/"+session, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.srv.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// A PreModelSwitch hook refuses a change of model or has the person confirm
// it; what a PostModelSwitch hook prints goes with the next request, once.
func TestModelSwitchHooks(t *testing.T) {
	h := newHookHarness(t, texts(4))
	in := h.mark + ".json"
	h.hooks(map[string]string{
		hooks.PreModelSwitch:  `cat > ` + in + `; case "$(cat ` + in + `)" in *'"to_model":"bad'*) echo retired >&2; exit 2;; *'"to_model":"free'*) echo '{"hookSpecificOutput":{"hookEventName":"PreModelSwitch","permissionDecision":"allow"}}';; *'"to_model":"ask'*) echo '{"systemMessage":"costs $1","hookSpecificOutput":{"hookEventName":"PreModelSwitch","permissionDecision":"ask","permissionDecisionReason":"really?"}}';; esac`,
		hooks.PostModelSwitch: `echo run >> ` + h.mark + `; echo delegate the work`,
	})
	id := h.turn("", "one", nil).SessionID
	was := func() string {
		s, err := h.srv.Store.GetSession(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return s.Model
	}
	before := was()
	if code, body := h.patch(id, `{"model":"bad-1","source":"picker"}`); code != http.StatusConflict || !strings.Contains(body, "model_switch_blocked") || !strings.Contains(body, "retired") || was() != before {
		t.Fatalf("%d %s, the model is %q", code, body, was())
	}
	var got map[string]any
	data, _ := os.ReadFile(in)
	if err := json.Unmarshal(data, &got); err != nil || got["source"] != "picker" || got["requested_model"] != "bad-1" || got["from_model"] == "" || got["cache_ttl"] != "5m" || got["pricing"] != "default" {
		t.Errorf("%v %s", err, data)
	}
	// "confirmed" counts only for a question that was asked.
	for _, body := range []string{`{"model":"ask-1","confirmed":true}`, `{"model":"ask-1"}`} {
		if code, out := h.patch(id, body); code != http.StatusConflict || !strings.Contains(out, "model_switch_ask") || !strings.Contains(out, "really?") || !strings.Contains(out, "costs $1") || was() != before {
			t.Fatalf("%s: %d %s", body, code, out)
		}
	}
	if code, out := h.patch(id, `{"model":"ask-1","confirmed":true}`); code != http.StatusOK || was() != "ask-1" {
		t.Fatalf("%d %s", code, out)
	}
	// The client's own question is asked unless a hook allows the switch.
	q := `,"question":"reads it all again"}`
	if code, out := h.patch(id, `{"model":"other-1"`+q); code != http.StatusConflict || !strings.Contains(out, "model_switch_ask") || !strings.Contains(out, "reads it all again") || was() != "ask-1" {
		t.Errorf("%d %s", code, out)
	}
	if code, out := h.patch(id, `{"model":"bad-1"`+q); code != http.StatusConflict || !strings.Contains(out, "model_switch_blocked") {
		t.Errorf("%d %s", code, out)
	}
	if code, out := h.patch(id, `{"model":"ask-1"`+q); code != http.StatusConflict || !strings.Contains(out, "reads it all again") {
		t.Errorf("the same model, maybe of another provider: %d %s", code, out)
	}
	if code, out := h.patch(id, `{"model":"free-1"`+q); code != http.StatusOK || was() != "free-1" {
		t.Errorf("%d %s", code, out)
	}
	if code, _ := h.patch(id, `{"model":"ask-1","confirmed":true}`); code != http.StatusConflict {
		t.Error(code)
	}
	if code, _ := h.patch(id, `{"model":"ask-1","confirmed":true}`); code != http.StatusOK {
		t.Error(code)
	}
	h.turn(id, "two", nil)
	if p := h.lastPrompt(); !strings.Contains(p, "Output of a PostModelSwitch hook the user configured:\ndelegate the work") {
		t.Errorf("the prompt after the switch: %q", p)
	}
	h.turn(id, "three", nil)
	if p := h.lastPrompt(); strings.Contains(p, "delegate") {
		t.Errorf("it is told twice: %q", p)
	}
	// The same model again is no switch.
	if code, _ := h.patch(id, `{"model":"ask-1"}`); code != http.StatusOK {
		t.Error(code)
	}
	if data, _ := os.ReadFile(h.mark); strings.Count(string(data), "run") != 3 {
		t.Errorf("PostModelSwitch ran %q", data)
	}
}

// Interrupt hooks run when a person stops a turn, not when the program ends.
func TestInterruptHook(t *testing.T) {
	for query, want := range map[string]string{
		"?via=terminal&reason=stop": `"via":"terminal"`,
		"":                          `"via":"client"`,
		"?via=terminal&reason=exit": "",
	} {
		h := newHookHarness(t, bashTurns("echo ready > ready; sleep 30"))
		h.hooks(map[string]string{hooks.Interrupt: "cat >> " + h.mark + "; echo >> " + h.mark})
		id := h.submit("", "go", nil)
		eventually(t, "the command runs", func() bool { return len(h.fake.Requests()) > 0 && h.srv.executor.Tracked(id) })
		rec := httptest.NewRecorder()
		h.srv.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/tasks/"+id+"/cancel"+query, nil))
		if rec.Code != http.StatusOK {
			t.Fatal(rec.Code, rec.Body.String())
		}
		eventually(t, "the turn ends", func() bool { return !h.srv.executor.Tracked(id) })
		h.srv.executor.asyncHooks.Wait()
		data, _ := os.ReadFile(h.mark)
		if got := string(data); want == "" && got != "" || !strings.Contains(got, want) || want != "" && (!strings.Contains(got, `"source":"user"`) || !strings.Contains(got, `"reason":"stop"`)) {
			t.Errorf("%q: %q", query, got)
		}
	}
}
