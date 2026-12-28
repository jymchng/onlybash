package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

func putTranscriptFile(t *testing.T, data, id, file string) {
	t.Helper()
	path := filepath.Join(data, "sessions", id, "memory", "transcript.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
}

// PRD-077. The server has no store here: a search only reads files, so it is
// the same with PostgreSQL.
func TestSearchSessions(t *testing.T) {
	data := t.TempDir()
	srv := New(Deps{Config: &config.Config{DataDir: data}, Version: "test"})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	putTranscriptFile(t, data, "ses_new", `{"entries":[{"role":"user","content":"hello"},{"role":"assistant","content":"The Gateway fix"}]}`)
	putTranscriptFile(t, data, "ses_none", `{"entries":[{"role":"user","content":"hello"}]}`)
	putTranscriptFile(t, data, "ses_bad", `{"entries":[{"role":"tool","content":"gateway`)
	putTranscriptFile(t, data, "ses_old", `{"entries":[{"role":"user","content":"gateway"}]}`)
	putTranscriptFile(t, data, "ses_other", `{"entries":[{"role":"user","content":"gateway"}]}`)
	c := client.New(ts.URL)
	var got []core.SearchLine
	visit := func(l core.SearchLine) { got = append(got, l) }
	if err := c.SearchSessions(context.Background(), "gateway", []string{"ses_new", "ses_none", "ses_bad", "ses_gone", "ses_old"}, visit); err != nil {
		t.Fatal(err)
	}
	if n := len(got); n == 0 || !got[n-1].Done || got[n-1].Searched != 5 || got[n-1].Bytes == 0 {
		t.Fatalf("%+v", got)
	}
	got = slices.DeleteFunc(got, func(l core.SearchLine) bool { return l.SessionID == "" })
	want := []core.SearchLine{
		{SessionID: "ses_new", Role: "assistant", Text: "The Gateway fix"},
		{SessionID: "ses_bad", Problem: core.SearchUnreadable},
		{SessionID: "ses_gone", Problem: core.SearchMissing},
		{SessionID: "ses_old", Role: "user", Text: "gateway"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
	for _, id := range []string{"../x", `..\x`, "..", "", "a/b"} {
		var failed *client.APIError
		if err := c.SearchSessions(context.Background(), "x", []string{id}, visit); !errors.As(err, &failed) || failed.Status != 400 {
			t.Errorf("%q: %v", id, err)
		}
	}
	if err := c.SearchSessions(context.Background(), "  ", nil, visit); err == nil {
		t.Error("an empty query is accepted")
	}
}

// The address of a pull request finds the conversation that worked on it.
func TestSearchPullRequest(t *testing.T) {
	data := t.TempDir()
	st := store.NewMemory()
	srv := New(Deps{Config: &config.Config{DataDir: data}, Version: "test", Store: st})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	now := time.Now()
	for id, link := range map[string]string{"ses_a": "https://github.com/o/r/pull/7", "ses_b": "https://github.com/o/r/pull/70"} {
		putTranscriptFile(t, data, id, `{"entries":[{"role":"user","content":"hello"}]}`)
		if err := st.CreateSession(context.Background(), &core.Session{ID: id, AgentID: "agt_1", MachineID: "m", Status: core.SessionRunning,
			PullRequests: []string{link}, CreatedAt: now, UpdatedAt: now, Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	var got []core.SearchLine
	err := client.New(ts.URL).SearchSessions(context.Background(), "https://github.com/o/r/pull/7/files", []string{"ses_a", "ses_b"}, func(l core.SearchLine) {
		if l.SessionID != "" {
			got = append(got, l)
		}
	})
	if err != nil || len(got) != 1 || got[0].SessionID != "ses_a" || got[0].Text != "https://github.com/o/r/pull/7" {
		t.Fatalf("%+v %v", got, err)
	}
}

// goneWriter is a client that leaves after the first line.
type goneWriter struct {
	*httptest.ResponseRecorder
	leave context.CancelFunc
	lines int
}

func (w *goneWriter) Write(b []byte) (int, error) {
	w.lines++
	w.leave()
	return w.ResponseRecorder.Write(b)
}

func TestSearchStopsWhenTheClientLeaves(t *testing.T) {
	data := t.TempDir()
	srv := New(Deps{Config: &config.Config{DataDir: data}, Version: "test"})
	var ids []string
	for i := range 20 {
		ids = append(ids, fmt.Sprint("ses_", i))
		putTranscriptFile(t, data, ids[i], `[{"role":"user","content":"gateway"}]`)
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &goneWriter{ResponseRecorder: httptest.NewRecorder(), leave: cancel}
	req := httptest.NewRequest("POST", "/v1/sessions/search", jsonBody(t, map[string]any{"query": "gateway", "session_ids": ids})).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	srv.searchSessions(w, req)
	if w.lines != 1 {
		t.Fatalf("%d lines after the client left", w.lines)
	}
}

func TestSearchOlderServer(t *testing.T) {
	for _, code := range []int{http.StatusNotFound, http.StatusMethodNotAllowed} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		err := client.New(ts.URL).SearchSessions(context.Background(), "x", []string{"ses_a"}, nil)
		ts.Close()
		if !errors.Is(err, client.ErrSearchUnsupported) {
			t.Errorf("%d: %v", code, err)
		}
	}
}

func jsonBody(t *testing.T, v any) io.Reader {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b)
}

// What a list of conversations shows beside the titles.
func TestSessionDetails(t *testing.T) {
	data := t.TempDir()
	st := store.NewMemory()
	srv := New(Deps{Config: &config.Config{DataDir: data}, Version: "test", Store: st})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	putTranscriptFile(t, data, "ses_a", "0123456789")
	now := time.Now()
	for _, s := range []*core.Session{{ID: "ses_a", Title: "Login", TitleAuto: true, Branch: "main", Background: true}, {ID: "ses_b"}} {
		s.AgentID, s.MachineID, s.Status, s.CreatedAt, s.Version = "agt_1", "m", core.SessionRunning, now, 1
		if err := st.CreateSession(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	c := client.New(ts.URL)
	got, err := c.SessionDetails(context.Background(), []string{"ses_a", "ses_b", "ses_gone"})
	want := map[string]core.SessionDetails{
		"ses_a": {SessionID: "ses_a", Title: "Login", TitleAuto: true, Branch: "main", Background: true, Bytes: 10},
		"ses_b": {SessionID: "ses_b"},
	}
	if err != nil || !maps.Equal(got, want) {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := c.SessionDetails(context.Background(), []string{"../ses_a"}); err == nil {
		t.Error("a path is taken for an id")
	}
}
