package model

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLookLocal(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://192.0.2.1:9")
	var elsewhere atomic.Int64
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		elsewhere.Add(1)
		fmt.Fprint(w, `{"data":[{"id":"stolen"}]}`)
	}))
	defer other.Close()
	answer := func(code int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code); fmt.Fprint(w, body) }
	}
	for name, c := range map[string]struct {
		serve    http.HandlerFunc
		detected bool
		key      bool
		models   string
	}{
		"models":       {answer(200, `{"object":"list","data":[{"id":"qwen3:8b"},{"id":"gemma3:4b"}]}`), true, false, "qwen3:8b gemma3:4b"},
		"none, Ollama": {answer(200, `{"object":"list","data":null}`), true, false, ""},
		"none":         {answer(200, `{"data":[]}`), true, false, ""},
		"wants a key":  {answer(401, `{"error":"Unauthorized"}`), true, true, ""},
		"a login page": {answer(401, `<html>`), false, false, ""},
		"a web page":   {answer(200, `<html>`), false, false, ""},
		"other JSON":   {answer(200, `{"status":"ok"}`), false, false, ""},
		"other data":   {answer(200, `{"data":[{"name":"x"}]}`), false, false, ""},
		"not found":    {answer(404, `{"object":"list","data":[{"id":"x"}]}`), false, false, ""},
		"hidden signs": {answer(200, `{"data":[{"id":"\u001b]0;x\u0007"},{"id":"a\u202eb"},{"id":"`+strings.Repeat("n", 300)+`"},{"id":"good"}]}`), true, false, "good"},
		"redirect":     {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL+"/v1/models", 302) }, false, false, ""},
		"says nothing": {func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, false, false, ""},
		"never stops": {func(w http.ResponseWriter, r *http.Request) {
			for r.Context().Err() == nil {
				if _, err := fmt.Fprint(w, strings.Repeat(" ", 1<<16)); err != nil {
					return
				}
			}
		}, false, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Errorf("asked %s with %v", r.URL.Path, r.Header)
				}
				c.serve(w, r)
			}))
			defer s.Close()
			start := time.Now()
			got := LookLocal(context.Background(), strings.Replace(s.URL, "http://127.0.0.1", "http://me:secret@localhost", 1)+"/v1")
			if !got.Reachable || got.Detected != c.detected || got.NeedsKey != c.key || strings.Join(got.Models, " ") != c.models {
				t.Errorf("%+v", got)
			}
			if d := time.Since(start); d > 10*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
	if elsewhere.Load() != 0 {
		t.Error("a redirect was followed")
	}
	gone := httptest.NewServer(nil)
	gone.Close()
	if got := LookLocal(context.Background(), gone.URL); got.Reachable || got.Detected {
		t.Errorf("nothing there: %+v", got)
	}
}

// Only addresses that cannot be another computer.
func TestOnThisComputer(t *testing.T) {
	for u, want := range map[string]bool{
		"http://localhost:11434/v1": true, "http://LOCALHOST/v1": true, "http://127.0.0.1:1": true, "http://127.9.9.9:1": true, "http://[::1]:8080/v1": true,
		"http://192.168.1.5:11434/v1": false, "http://gpu-box:11434/v1": false, "http://localhost.example.com/v1": false, "http://0.0.0.0:1/v1": false,
		"http://127.0.0.1.example.com/v1": false, "http://localhost@example.com/v1": false, "https://api.openai.com/v1": false, "": false, "://": false,
	} {
		if got := OnThisComputer(u); got != want {
			t.Errorf("%q: %v", u, got)
		}
	}
}
