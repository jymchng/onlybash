package runtime_test

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The pages are what Bing answered on 2026-12-25, cut to their first
// results (research/web-search-results.md).
func TestSearchResultsThatDoNotFit(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		page, query string
		want        string // "" for no good result
	}{
		"nothing in common":   {"bing-other-topic", "bubbletea textinput cursor blink", ""},
		"only the first word": {"bing-first-word", "rust borrow checker mutable reference in loop", ""},
		"the answer":          {"bing-right", "what is the capital of Australia", `"count":4`},
		"one word asked":      {"bing-first-word", "rust", `"count":4`},
		"another form":        {"bing-first-word", "installing rust languages", `"count":2`},
		"only common words":   {"bing-right", "what is it", `"count":4`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mux := http.NewServeMux()
			mux.HandleFunc("/bing", func(w http.ResponseWriter, r *http.Request) {
				http.ServeFile(w, r, filepath.Join("testdata", "websearch", c.page+".html"))
			})
			mux.HandleFunc("/ddg", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
			srv := httptest.NewServer(mux)
			defer srv.Close()
			tr := newTestRun(t, toolTurn(call("c1", "web_search", map[string]any{"query": c.query})), textTurn("ok", model.Usage{}))
			tr.cfg.Web = &runtime.WebConfig{SearchURL: srv.URL + "/ddg", BingURL: srv.URL + "/bing"}
			if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
				t.Fatal(err)
			}
			got := toolResults(tr.script.requests[1])[0]
			if c.want != "" {
				if !strings.Contains(got, c.want) || strings.Contains(got, "No good result") {
					t.Fatalf("want %s: %s", c.want, got)
				}
				return
			}
			if !strings.Contains(got, `"count":0`) || !strings.Contains(got, "No good result (4 left out)") || !strings.Contains(got, "web_fetch") || !strings.Contains(got, "BRAVE_API_KEY") ||
				strings.Contains(got, "YouTube") || strings.Contains(got, "Survive") {
				t.Fatalf("unrelated results went to the model: %s", got)
			}
		})
	}
}

// With webSearch "provider" the API of the model searches; other providers
// and the setting left out keep the search pages.
func TestProviderSearch(t *testing.T) {
	t.Parallel()
	const found = `[{"type":"server_tool_use","id":"s1","name":"web_search","input":{"query":"go release"}},
{"type":"web_search_tool_result","tool_use_id":"s1","content":[
{"type":"web_search_result","url":"https://go.dev/doc/go1.26","title":"Go 1.26","page_age":"February 10, 2026","encrypted_content":"x"},
{"type":"web_search_result","url":"https://go.dev/doc/go1.26","title":"Go 1.26","encrypted_content":"x"},
{"type":"web_search_result","url":"https://spam.test/x","title":"Spam","encrypted_content":"x"}]},
{"type":"text","text":"Go 1.26 is the newest."}]`
	const refused = `[{"type":"web_search_tool_result","tool_use_id":"s1","content":{"type":"web_search_tool_result_error","error_code":"too_many_requests"}}]`
	for name, c := range map[string]struct {
		content string
		args    map[string]any
		on      bool
		deny    string
		want    []string
		sent    string
	}{
		"found": {found, map[string]any{"query": "go release", "blocked_domains": []string{"https://spam.test/", "*.spam.test"}}, true, "",
			[]string{`"engine":"anthropic"`, `"count":1`, `"url":"https://go.dev/doc/go1.26"`, `"age":"February 10, 2026"`, `"summary":"Go 1.26 is the newest."`}, `"blocked_domains":["spam.test"]`},
		"both lists": {found, map[string]any{"query": "go release", "allowed_domains": []string{"go.dev"}, "blocked_domains": []string{"spam.test"}}, true, "",
			[]string{`"count":1`}, `"allowed_domains":["go.dev"]`},
		"refused": {refused, map[string]any{"query": "go release"}, true, "", []string{"the provider's search failed: too_many_requests"}, ""},
		"denied":  {found, map[string]any{"query": "go release"}, true, "WebSearch", []string{`unknown tool \"web_search\"`}, ""},
		"off":     {found, map[string]any{"query": "go release"}, false, "", []string{"No good result"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var searches []string
			mux := http.NewServeMux()
			mux.HandleFunc("/none", func(http.ResponseWriter, *http.Request) {})
			mux.HandleFunc("/v1/messages", func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				body, content := string(raw), `[{"type":"text","text":"ok"}]`
				if strings.Contains(body, "web_search_20250305") {
					searches = append(searches, body)
					content = c.content
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"role":"assistant","stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1,"server_tool_use":{"web_search_requests":3}},"content":`+content+`}`)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			api, err := model.NewAnthropic(model.ProviderConfig{Name: "anthropic", APIKey: "k", BaseURL: srv.URL, Model: "m"})
			if err != nil {
				t.Fatal(err)
			}
			tr := newTestRun(t, toolTurn(call("c1", "web_search", c.args)), textTurn("ok", model.Usage{}))
			tr.cfg.Provider = searching{tr.cfg.Provider, api}
			tr.cfg.ProviderSearch = c.on
			tr.cfg.Web = &runtime.WebConfig{SearchURL: srv.URL + "/none"}
			if c.deny != "" {
				tr.cfg.Rules = &runtime.PermissionRules{Deny: []string{c.deny}}
			}
			tr.cfg.Pricing = model.Pricing{}
			res, err := tr.engine.Run(context.Background(), tr.cfg)
			if err != nil {
				t.Fatal(err)
			}
			got := toolResults(tr.script.requests[1])[0]
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("want %s: %s", w, got)
				}
			}
			asked := c.on && c.deny == ""
			if asked != (len(searches) == 1) {
				t.Fatalf("%d searches sent", len(searches))
			}
			if asked {
				if math.Abs(res.Cost-0.03) > 1e-9 {
					t.Errorf("three searches cost %v", res.Cost)
				}
				if !strings.Contains(searches[0], c.sent) || strings.Contains(searches[0], `"input_schema"`) ||
					strings.Contains(searches[0], "allowed_domains") && strings.Contains(searches[0], "blocked_domains") {
					t.Errorf("request: %s", searches[0])
				}
			}
		})
	}
}

// searching is the script of the run, whose searches go to api.
type searching struct {
	model.Provider
	api *model.Anthropic
}

func (searching) Name() string { return "anthropic" }

func (s searching) Complete(ctx context.Context, req model.Request) (*model.Response, error) {
	if req.Search != nil {
		return s.api.Complete(ctx, req)
	}
	return s.Provider.Complete(ctx, req)
}

// The searches the API made stand in the last event of a stream.
func TestSearchesOfAStream(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range []string{
			`{"type":"message_start","message":{"role":"assistant","usage":{"input_tokens":5}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"web_search_tool_result","tool_use_id":"s","content":[{"type":"web_search_result","url":"https://go.dev/","title":"Go"}]}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2,"server_tool_use":{"web_search_requests":2}}}`,
			`{"type":"message_stop"}`,
		} {
			_, _ = io.WriteString(w, "data: "+e+"\n\n")
		}
	}))
	defer srv.Close()
	api, err := model.NewAnthropic(model.ProviderConfig{Name: "anthropic", APIKey: "k", BaseURL: srv.URL, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := api.Complete(context.Background(), model.Request{Search: &model.Search{MaxUses: 8}})
	if err != nil || res.Usage.WebSearches != 2 || len(res.Found) != 1 || res.Found[0].URL != "https://go.dev/" {
		t.Fatalf("%+v %v", res, err)
	}
	if usd := model.UsageCost(res.Usage, model.Pricing{}); math.Abs(usd-0.02) > 1e-9 {
		t.Fatalf("cost %v", usd)
	}
}
