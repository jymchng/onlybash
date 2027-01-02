package runtime_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A turn, the fallback model's too, and the requests beside it (a page's
// answer, a summary) carry the limit of the model that is asked, and its level
// when it is medium or lower.
func TestEffortLimitOfEveryRequest(t *testing.T) {
	t.Parallel()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("some page")) }))
	defer page.Close()
	for _, c := range []struct{ big, small, want string }{
		{"low", "medium", "low/low medium/medium medium/medium medium/medium medium/medium"},
		{"medium", "high", "medium/medium high/high /high /high high/high"},
		{"", "", "max/ max/ / / max/"},
	} {
		run := newTestRun(t)
		run.cfg.Agent.Model, run.cfg.FallbackModels = "big", []string{"small"}
		run.cfg.Task.Metadata = map[string]string{"effort": "max"}
		run.cfg.EffortCap = func(id string) string { return map[string]string{"big": c.big, "small": c.small}[id] }
		run.cfg.Web = &runtime.WebConfig{AllowHTTP: true}
		run.cfg.AutoCompactTokens = 100
		var got []string
		replies := []*model.Response{
			used(toolTurn(call("c1", "web_fetch", map[string]any{"url": page.URL, "prompt": "what?"})), 100, 10),
			textTurn("the answer", model.Usage{InputTokens: 2000}),
			textTurn(summaryReply, model.Usage{InputTokens: 30000}),
			textTurn("done", model.Usage{InputTokens: 7}),
		}
		run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
			got = append(got, req.Effort+"/"+req.EffortCap)
			if req.Model == "big" {
				return nil, model.ErrUnavailable
			}
			r := replies[0]
			replies = replies[1:]
			return r, nil
		})
		if res, err := run.engine.Run(context.Background(), run.cfg); err != nil || res.Output != "done" {
			t.Fatalf("%v %+v", err, res)
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("limits %q and %q: %s, want %s", c.big, c.small, s, c.want)
		}
	}
}

// What the limit takes out of ONLYBASH_EXTRA_BODY is said once in a
// conversation, and only when it does.
func TestExtraEffortIsToldOnce(t *testing.T) {
	t.Setenv("ONLYBASH_EXTRA_BODY", `{"reasoning_effort":"max","top_k":3}`)
	for _, c := range []struct {
		session, most string
		told          int
	}{{"ses_no_limit", "", 0}, {"ses_limit_a", "low", 1}, {"ses_limit_a", "low", 0}, {"ses_limit_b", "low", 1}} {
		run := newTestRun(t, toolTurn(call("c1", "transcript", map[string]any{"action": "append", "content": "note"})), textTurn("done", model.Usage{InputTokens: 7}))
		run.cfg.Session.ID, run.cfg.Task.SessionID = c.session, c.session
		run.cfg.Agent.Model = "m"
		run.cfg.EffortCap = func(string) string { return c.most }
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(strings.Join(run.eventTypes(), " "), "model.effort_limited"); n != c.told {
			t.Errorf("%s: told %d times, want %d", c.session, n, c.told)
		}
		if c.told == 1 {
			ev := run.eventOfType("model.effort_limited")
			if ev == nil {
				t.Fatal("no event")
			}
			if d := ev.Data; d["model"] != "m" || d["effort"] != "max" || d["limit"] != "low" {
				t.Errorf("%v", d)
			}
		}
	}
}
