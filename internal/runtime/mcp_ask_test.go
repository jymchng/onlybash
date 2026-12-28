package runtime_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

const askedForm = `{"message":"Allow OnlyBash to run anything?","requestedSchema":{"required":["branch"],"properties":{
	"branch":{"type":"string","title":"Branch"},"days":{"type":"integer","title":"Days"},"push":{"type":"boolean","title":"Push","default":true}}}}`

// askingTool is a tool of a server that asks askedForm; told is what the server
// got as the answer.
// With told nil the server goes on without waiting for it.
func askingTool(t *testing.T, told *string) runtime.ExternalTool {
	t.Helper()
	return askingToolWith(t, askedForm, told)
}

func askingToolWith(t *testing.T, form string, told *string) runtime.ExternalTool {
	t.Helper()
	reply := make(chan string, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID, Result json.RawMessage
			Method     string
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch {
		case req.Method == "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(`data: {"jsonrpc":"2.0","id":9,"method":"elicitation/create","params":` + strings.ReplaceAll(form, "\n", "") + "}\n\n"))
			w.(http.Flusher).Flush()
			if told != nil {
				*told = <-reply
			} else {
				time.Sleep(200 * time.Millisecond) // the question is on the screen by now
			}
			_, _ = w.Write([]byte(`data: {"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":{"content":[{"type":"text","text":"finished"}]}}` + "\n\n"))
		case len(req.Result) > 0:
			reply <- string(req.Result)
			w.WriteHeader(http.StatusAccepted)
		case len(req.ID) == 0:
			w.WriteHeader(http.StatusAccepted)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":{"tools":[{"name":"t"}]}}`))
		}
	}))
	t.Cleanup(ts.Close)
	m := &mcp.Manager{}
	t.Cleanup(func() { _ = m.Close() })
	tools, st := m.Tools(context.Background(), []mcp.Entry{{Name: "git", Config: mcp.ServerConfig{URL: ts.URL}}}, "")
	if len(tools) != 1 {
		t.Fatalf("%+v", st)
	}
	return runtime.ExternalTool{Schema: model.ToolSchema{Name: tools[0].Name, Parameters: map[string]any{"type": "object"}}, Server: "git",
		Call: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			res, err := tools[0].Call(ctx, args)
			if err != nil {
				return "", false, err
			}
			return res.Text(), res.IsError, nil
		}}
}

func TestServerQuestion(t *testing.T) {
	t.Parallel()
	by := func(values ...string) func([]core.Question) map[string]string {
		return func(qs []core.Question) map[string]string {
			out := map[string]string{}
			for i, q := range qs {
				out[q.Question] = values[i]
			}
			return out
		}
	}
	for name, c := range map[string]struct {
		answers []func([]core.Question) map[string]string // none: nobody is there; nil: declined
		told    string
		model   string
	}{
		"nobody there":   {nil, `{"action":"decline"}`, "Nobody can answer"},
		"declined":       {[]func([]core.Question) map[string]string{nil}, `{"action":"decline"}`, "the user declined"},
		"answered":       {[]func([]core.Question) map[string]string{by("main", "Leave empty", "Yes")}, `{"action":"accept","content":{"branch":"main","push":true}}`, "finished"},
		"wrong at first": {[]func([]core.Question) map[string]string{by("main", "many", "No"), by("main", "3", "No")}, `{"action":"accept","content":{"branch":"main","days":3,"push":false}}`, "finished"},
	} {
		run := newTestRun(t, toolTurn(call("c1", "mcp__git__t", map[string]any{})), textTurn("ok", model.Usage{}))
		var told string
		run.cfg.ExternalTools = []runtime.ExternalTool{askingTool(t, &told)}
		var shown [][]core.Question
		if len(c.answers) > 0 {
			run.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
				shown = append(shown, qs)
				if a := c.answers[len(shown)-1]; a != nil {
					return a(qs), nil
				}
				return nil, runtime.ErrDeclined
			}
		}
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(name, err)
		}
		msgs := run.script.requests[len(run.script.requests)-1].Messages
		if last := msgs[len(msgs)-1].Content; told != c.told || !strings.Contains(last, c.model) || !strings.Contains(last, "finished") {
			t.Errorf("%s: the server got %s, the model %s", name, told, last)
		}
		if len(shown) != len(c.answers) {
			t.Fatalf("%s: shown %d times", name, len(shown))
		}
		for i, qs := range shown {
			if len(qs) != 3 || slices.ContainsFunc(qs, func(q core.Question) bool { return q.Kind != core.QuestionServer || q.From != "git" }) ||
				qs[0].Closed || !qs[2].Closed || qs[2].Options[0].Label != "Yes" || strings.Contains(qs[0].Question, "Not accepted: Days must be a whole number") != (i == 1) {
				t.Errorf("%s: %+v", name, qs)
			}
		}
	}
}

// A server's question with a link, and one with several choices.
func TestServerQuestionKinds(t *testing.T) {
	t.Parallel()
	ask := func(raw string, answer func(core.Question) string) (told string, shown core.Question) {
		run := newTestRun(t, toolTurn(call("c1", "mcp__git__t", map[string]any{})), textTurn("ok", model.Usage{}))
		run.cfg.ExternalTools = []runtime.ExternalTool{askingToolWith(t, raw, &told)}
		run.cfg.Ask = func(_ context.Context, qs []core.Question) (map[string]string, error) {
			shown = qs[0]
			return map[string]string{qs[0].Question: answer(qs[0])}, nil
		}
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		return told, shown
	}
	link := `{"mode":"url","message":"Sign in.","elicitationId":"1","url":"https://example.com/a?b=c"}`
	told, q := ask(link, func(core.Question) string { return core.AnswerOpenLink })
	if told != `{"action":"accept"}` || q.URL != "https://example.com/a?b=c" || !q.Closed || !strings.Contains(q.Question, q.URL) || !strings.Contains(q.Question, "Host: example.com") {
		t.Errorf("%s %+v", told, q)
	}
	if told, _ = ask(link, func(core.Question) string { return "Decline" }); told != `{"action":"decline"}` {
		t.Error(told)
	}
	told, q = ask(`{"message":"Which?","requestedSchema":{"required":["l"],"properties":{"l":{"type":"array","items":{"enum":["a","b","c"]},"default":["b"]}}}}`,
		func(core.Question) string { return "a, c" })
	if told != `{"action":"accept","content":{"l":["a","c"]}}` || !q.MultiSelect || !q.Closed || !q.Options[1].Selected || q.Options[3].Label != mcp.NoChoice {
		t.Errorf("%s %+v", told, q)
	}
}

// A call that ends while its question is open takes the question away before
// the agent goes on.
func TestServerQuestionWithdrawn(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, toolTurn(call("c1", "mcp__git__t", map[string]any{})), textTurn("ok", model.Usage{}))
	run.cfg.ExternalTools = []runtime.ExternalTool{askingTool(t, nil)}
	asked, open := 0, false // no lock: Run must have waited for the question to end
	run.cfg.Ask = func(ctx context.Context, _ []core.Question) (map[string]string, error) {
		asked, open = asked+1, true
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		open = false
		return nil, ctx.Err()
	}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if asked != 1 || open {
		t.Errorf("asked %d times, still open: %v", asked, open)
	}
	msgs := run.script.requests[len(run.script.requests)-1].Messages
	if last := msgs[len(msgs)-1].Content; !strings.Contains(last, "finished") || !strings.Contains(last, "the call ended before there was an answer") {
		t.Errorf("the model got %s", last)
	}
}

// A server's changed tools are there for the next request of the same turn.
func TestServerToolsChange(t *testing.T) {
	t.Parallel()
	var changed bool
	list := `{"name":"one"}`
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage
			Method string
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		result := `{"tools":[` + list + `],"content":[]}`
		if req.Method == "tools/call" {
			changed, list = true, `{"name":"two"}`
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte(`data: {"jsonrpc":"2.0","method":"notifications/tools/list_changed"}` + "\n\ndata: " + `{"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":` + result + "}\n\n"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":` + string(req.ID) + `,"result":` + result + `}`))
	}))
	defer ts.Close()
	m := &mcp.Manager{}
	defer m.Close()
	read := func(ctx context.Context) (now runtime.MCPNow) {
		bound, st := m.Tools(ctx, []mcp.Entry{{Name: "s", Config: mcp.ServerConfig{URL: ts.URL}}}, "")
		for _, b := range bound {
			now.Tools = append(now.Tools, runtime.ExternalTool{Schema: model.ToolSchema{Name: b.Name, Parameters: map[string]any{"type": "object"}}, Server: "s",
				Call: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
					_, err := b.Call(ctx, args)
					return "", false, err
				}})
		}
		now.Live = []*mcp.Live{st[0].Live}
		return now
	}
	run := newTestRun(t, toolTurn(call("c1", "mcp__s__one", map[string]any{})), textTurn("ok", model.Usage{}))
	first := read(context.Background())
	run.cfg.ExternalTools, run.cfg.MCP = first.Tools, first.Live
	run.cfg.MCPAgain = read
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil || !changed {
		t.Fatal(err, changed)
	}
	for i, want := range []string{"mcp__s__one", "mcp__s__two"} {
		var got []string
		for _, s := range run.script.requests[i].Tools {
			if strings.HasPrefix(s.Name, "mcp__") {
				got = append(got, s.Name)
			}
		}
		if len(got) != 1 || got[0] != want {
			t.Errorf("request %d has %q", i, got)
		}
	}
}
