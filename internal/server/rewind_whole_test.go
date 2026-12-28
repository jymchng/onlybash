package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// Card #457: after /compact, /rewind listed only what came later. The prompts
// before it can be chosen now, with their files and todos.
func TestRewindBeforeASummary(t *testing.T) {
	r := newRewindRig(t)
	run := func(cmd string) model.FakeTurn {
		return model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "c" + cmd[:1], Name: "bash", Arguments: `{"command":"` + cmd + `","description":"run"}`}}}
	}
	todo := model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "t", Name: "todo_write", Arguments: `{"todos":[{"content":"first","status":"completed"}]}`}}}
	again := model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "u", Name: "todo_write", Arguments: `{"todos":[{"content":"second","status":"completed"}]}`}}}
	long := strings.Repeat("word ", 600)
	r.srv.Provider = model.NewFake([]model.FakeTurn{
		todo, {Text: "one " + long}, run("echo two > two.txt"), again, {Text: "two " + long},
		{Text: "<summary>It went well.</summary>"}, {Text: "three"},
	})
	ses := r.turn("", "one").SessionID
	second := r.turn(ses, "two").ID
	compact := func(body string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/sessions/"+ses+"/compact", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.srv.Handler().ServeHTTP(w, req)
		return w.Code
	}
	if code := compact(`{}`); code != 200 {
		t.Fatal(code)
	}
	r.turn(ses, "three")

	// An older client counts what the conversation is now.
	if ps := r.prompts(ses); len(ps) != 2 || ps[1]["text"] != "three" {
		t.Fatalf("%v", ps)
	}
	resp, err := http.Get(r.url + "/v1/sessions/" + ses + "/rewind?whole=true")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var info map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	ps, _ := info["prompts"].([]any)
	if len(ps) != 3 || len(info["entries"].([]any)) < 6 {
		t.Fatalf("%v", info)
	}
	two := ps[1].(map[string]any)
	if two["text"] != "two" || two["summarized"] != true || two["files"] != 1.0 || two["can_restore_files"] != true {
		t.Fatalf("%v", two)
	}
	if code := compact(`{"part":"from","prompt":2,"whole":true,"task_id":"` + second + `"}`); code != http.StatusConflict {
		t.Errorf("a prompt that is summarized already: %d", code)
	}
	if code, out := r.call("POST", ses, map[string]any{"task_id": second, "scope": "both"}); code != 200 || out["conversation"] != "cut" {
		t.Fatalf("%d %v", code, out)
	}
	r.want("two.txt", "absent")
	tr, err := (&rewinder{r.srv}).transcript(ses)
	if err != nil {
		t.Fatal(err)
	}
	entries := tr.Entries()
	if entries[0].Content != "one" || !strings.HasPrefix(entries[len(entries)-1].Content, "one word") {
		t.Fatalf("the conversation is %d messages, the first %.80q", len(entries), entries[0].Content)
	}
}
