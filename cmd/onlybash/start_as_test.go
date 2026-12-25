package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
)

func TestStartAs(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	mux := http.NewServeMux()
	say := func(status int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		}
	}
	capabilities := `"main_agent"`
	mux.HandleFunc("GET /v1/runtime/info", func(w http.ResponseWriter, r *http.Request) { say(200, `{"capabilities":[`+capabilities+`]}`)(w, r) })
	mux.HandleFunc("GET /v1/agents/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.PathValue("id") == "agt_1" {
			say(200, `{"id":"agt_1"}`)(w, r)
			return
		}
		say(404, `{"error":{"code":"not_found","message":"agent not found"}}`)(w, r)
	})
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) {
		if n := r.URL.Query().Get("name"); n == "both" || n == "old" {
			say(200, `{"agents":[{"id":"agt_1"}]}`)(w, r)
			return
		}
		say(200, `{"agents":[]}`)(w, r)
	})
	mux.HandleFunc("POST /v1/agent-definitions/main", func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		if body := string(b[:n]); strings.Contains(body, `"both"`) || strings.Contains(body, `"file"`) {
			say(200, `{"name":"x"}`)(w, r)
			return
		}
		say(400, `{"error":{"code":"invalid_request","message":"there is no agent. There are: a, b"}}`)(w, r)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := client.New(srv.URL)
	for _, x := range []struct {
		flag, setting, want, note, err string
		set                            bool
	}{
		{flag: "file", set: true, want: "x"},
		{flag: "both", set: true, want: "x", note: "--agent agt_1"},
		{flag: "old", set: true},   // only the server has it
		{flag: "agt_1", set: true}, // an id
		{flag: "nosuch", set: true, err: "there is no agent. There are: a, b"},
		{setting: "file", want: "x"},
		{setting: "old", err: `To start without it: --agent ""`}, // the setting names files only
		{setting: "nosuch", set: true},                           // --agent ""
		{},
	} {
		s := startAs{c: c, server: x.flag, set: x.set, flag: &config.Settings{Agent: x.setting}}
		def, notes, err := s.resolve(t.Context())
		got := ""
		if def != nil {
			got = def.Name
		}
		if got != x.want || !strings.Contains(strings.Join(notes, ""), x.note) || (x.note == "") != (len(notes) == 0) || (err == nil) != (x.err == "") || err != nil && !strings.Contains(err.Error(), x.err) {
			t.Errorf("%+v: %q %q %v", x, got, notes, err)
		}
	}
	capabilities = ""
	if _, _, err := (&startAs{c: c, server: "file", set: true}).resolve(t.Context()); err == nil || !strings.Contains(err.Error(), "onlybash restart") {
		t.Errorf("an older server: %v", err)
	}
}
