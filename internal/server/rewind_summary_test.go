package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// Card P14 over the API: the prompt is checked, the summary's tokens are in
// the day's spending, and undo brings the messages back.
func TestSummarizeFromAPrompt(t *testing.T) {
	r := newRewindRig(t)
	usage := model.Usage{InputTokens: 700, OutputTokens: 11}
	r.srv.Provider = model.NewFake([]model.FakeTurn{
		{Text: "first " + strings.Repeat("word ", 600)}, {Text: "second " + strings.Repeat("word ", 600)},
		{Text: "<summary>It went well.</summary>", Usage: usage},
	})
	ses := r.turn("", "one").SessionID
	second := r.turn(ses, "two").ID
	compact := func(body string) (int, string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/sessions/"+ses+"/compact", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.srv.Handler().ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	for body, want := range map[string]int{
		`{"part":"middle","prompt":2}`:                http.StatusBadRequest,
		`{"part":"from"}`:                             http.StatusBadRequest,
		`{"prompt":2}`:                                http.StatusBadRequest,
		`{"part":"from","prompt":2,"task_id":"tsk"}`:  http.StatusConflict,
		`{"part":"from","prompt":9,"task_id":"tsk"}`:  http.StatusConflict,
		`{"part":"up_to","prompt":1,"task_id":"tsk"}`: http.StatusConflict,
	} {
		if code, out := compact(body); code != want {
			t.Errorf("%s: %d %s", body, code, out)
		}
	}
	if code, out := compact(`{"part":"from","prompt":2,"task_id":"` + second + `"}`); code != 200 || !strings.Contains(out, `"tokens":711`) {
		t.Fatalf("%d %s", code, out)
	}
	_, info := r.call("GET", ses, nil)
	if ps := r.prompts(ses); len(ps) != 2 || ps[0]["text"] != "one" || info["undo_summary"] != true || info["summaries"] != true {
		t.Fatalf("%v", info)
	}
	r.srv.ledger.flush()
	rows, err := r.srv.Store.ListSpending(context.Background(), "")
	tokens := int64(0)
	for _, x := range rows {
		tokens += x.InputTokens
	}
	if err != nil || tokens != 700 {
		t.Errorf("counted %d %v", tokens, err)
	}
	if code, out := r.call("POST", ses, map[string]any{"undo": true, "scope": "summary"}); code != 200 || out["conversation"] != "restored" {
		t.Fatalf("%d %v", code, out)
	}
	if ps := r.prompts(ses); len(ps) != 2 || ps[1]["task_id"] != second {
		t.Errorf("after undo: %v", ps)
	}
	if code, _ := r.call("POST", ses, map[string]any{"undo": true, "scope": "summary"}); code != http.StatusConflict {
		t.Errorf("nothing to undo: %d", code)
	}
}
