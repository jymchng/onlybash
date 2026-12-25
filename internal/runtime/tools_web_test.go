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

func TestWebFetchAndSearch(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>x</title><script>evil()</script></head><body>
<h1>Release notes</h1><p>Version <b>2.0</b> adds &amp; fixes.</p><ul><li>Fast</li><li>Safe</li></ul>
<a href="https://example.test/more">More</a></body></html>`))
	})
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.test/new", http.StatusFound)
	})
	mux.HandleFunc("/ddg", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("q") != "go release" {
			http.Error(w, "bad query", 400)
			return
		}
		_, _ = w.Write([]byte(`<div class="result"><a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgo.dev%2Fdoc%2Fgo1.26&amp;rut=x">Go 1.26 <b>Release</b> Notes</a>
<a class="result__snippet" href="#">The latest Go release, version 1.26.</a></div>
<div class="result"><a class="result__a" href="https://spam.test/x">Spam</a><a class="result__snippet">junk</a></div>`))
	})
	mux.HandleFunc("/bing", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "go downloads" {
			http.Error(w, "bad", 400)
			return
		}
		// "a1" + base64url("https://go.dev/dl/")
		_, _ = w.Write([]byte(`<ol><li class="b_algo" data-id><h2><a href="https://www.bing.com/ck/a?!&amp;&amp;p=x&amp;u=a1aHR0cHM6Ly9nby5kZXYvZGwv&amp;ntb=1"><strong>Go</strong> downloads</a></h2>
<div><p class="b_lineclamp2">All Go releases &amp; checksums.</p></div></li></ol>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	tr := newTestRun(t,
		toolTurn(
			call("c1", "web_fetch", map[string]any{"url": srv.URL + "/page", "prompt": ""}),
			call("c2", "web_fetch", map[string]any{"url": srv.URL + "/moved", "prompt": "what is new?"}),
			call("c3", "web_search", map[string]any{"query": "go release", "blocked_domains": []string{"spam.test"}}),
			call("c4", "web_search", map[string]any{"query": "go downloads"}),
		),
		textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}),
	)
	tr.cfg.Web = &runtime.WebConfig{SearchURL: srv.URL + "/ddg", BingURL: srv.URL + "/bing", AllowHTTP: true}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	res := toolResults(tr.script.requests[1])
	page := res[0]
	for _, want := range []string{"# Release notes", "Version 2.0 adds \\u0026 fixes.", "- Fast", "More (https://example.test/more)"} {
		if !strings.Contains(page, want) {
			t.Fatalf("page missing %q: %s", want, page)
		}
	}
	if strings.Contains(page, "evil") {
		t.Fatalf("script kept: %s", page)
	}
	if !strings.Contains(res[1], `"redirect":"https://elsewhere.test/new"`) || !strings.Contains(res[1], "call web_fetch again") {
		t.Fatalf("redirect: %s", res[1])
	}
	if !strings.Contains(res[2], `"url":"https://go.dev/doc/go1.26"`) || !strings.Contains(res[2], `"title":"Go 1.26 Release Notes"`) ||
		!strings.Contains(res[2], "The latest Go release") || strings.Contains(res[2], "spam.test") {
		t.Fatalf("search: %s", res[2])
	}
	if !strings.Contains(res[3], `"engine":"bing"`) || !strings.Contains(res[3], `"url":"https://go.dev/dl/"`) || !strings.Contains(res[3], `"title":"Go downloads"`) || !strings.Contains(res[3], "All Go releases") {
		t.Fatalf("bing: %s", res[3])
	}
}

func TestWebToolsCanBeWithheld(t *testing.T) {
	t.Parallel()
	tr := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
	tr.cfg.NoWeb = true
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if toolNamed(tr.script.requests[0], "web_fetch") != nil || toolNamed(tr.script.requests[0], "web_search") != nil {
		t.Fatal("web tools offered with NoWeb")
	}
}
