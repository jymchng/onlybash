package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCreateAgent(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/agents" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("content type %q", got)
		}
		var in AgentCreate
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if in.Name != "research-agent" {
			t.Errorf("name %q", in.Name)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"agt_1","name":"research-agent","version":1}`))
	}))
	defer srv.Close()

	c := New(srv.URL)
	got, err := c.CreateAgent(context.Background(), AgentCreate{Name: "research-agent", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "agt_1" {
		t.Fatalf("id %q", got.ID)
	}
}

func TestAPIErrorMapping(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"agent not found","request_id":"req-1"}}`))
	}))
	defer srv.Close()

	c := New(srv.URL)
	_, err := c.GetAgent(context.Background(), "agt_missing")
	if err == nil {
		t.Fatal("want error")
	}
	if !IsNotFound(err) {
		t.Fatalf("want not found, got %v", err)
	}
	var apiErr *APIError
	if !asAPIError(err, &apiErr) {
		t.Fatalf("want *APIError, got %T", err)
	}
	if apiErr.Code != "not_found" || apiErr.RequestID != "req-1" {
		t.Fatalf("unexpected error %+v", apiErr)
	}
	if !strings.Contains(apiErr.Error(), "agent not found") {
		t.Fatalf("error string %q", apiErr.Error())
	}
}

func TestBearerToken(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sekret" {
			t.Errorf("auth header %q", got)
		}
		_, _ = w.Write([]byte(`{"agents":[]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, WithToken("sekret"))
	if _, err := c.ListAgents(context.Background(), AgentListFilter{}); err != nil {
		t.Fatal(err)
	}
}

func TestSubmitTaskIdempotencyKey(t *testing.T) {
	t.Parallel()
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("Idempotency-Key")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"task_id":"tsk_1","state":"ACCEPTED"}`))
	}))
	defer srv.Close()

	c := New(srv.URL)
	ref, err := c.SubmitTask(context.Background(), "agt_1", TaskSubmit{Input: "hi"}, "idem-9")
	if err != nil {
		t.Fatal(err)
	}
	if ref.TaskID != "tsk_1" {
		t.Fatalf("task id %q", ref.TaskID)
	}
	if seen != "idem-9" {
		t.Fatalf("idempotency header %q", seen)
	}
}

func TestStreamEvents(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Accept"), "text/event-stream") {
			t.Errorf("accept %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		frames := []string{
			`data: {"event_id":"e1","type":"task.started","task_id":"tsk_1"}`,
			`data: {"event_id":"e2","type":"tool.start","data":{"tool":"bash"}}`,
			`data: {"event_id":"e3","type":"task.completed"}`,
		}
		for _, f := range frames {
			_, _ = w.Write([]byte(f + "\n\n"))
			if fl != nil {
				fl.Flush()
			}
		}
	}))
	defer srv.Close()

	c := New(srv.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stream, err := c.StreamEvents(ctx, "tsk_1")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()

	var got []string
	for ev := range stream.Events {
		got = append(got, ev.Type)
		if len(got) == 3 {
			break
		}
	}
	if len(got) != 3 || got[0] != "task.started" || got[2] != "task.completed" {
		t.Fatalf("events %v", got)
	}
}

func TestStreamEventsCancellation(t *testing.T) {
	t.Parallel()
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		_, _ = w.Write([]byte(`data: {"event_id":"e1","type":"task.started"}` + "\n\n"))
		if fl != nil {
			fl.Flush()
		}
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(block)

	c := New(srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := c.StreamEvents(ctx, "tsk_2")
	if err != nil {
		t.Fatal(err)
	}
	<-stream.Events
	cancel()
	select {
	case <-stream.Done:
	case <-time.After(5 * time.Second):
		t.Fatal("stream did not stop after cancellation")
	}
}

func asAPIError(err error, target **APIError) bool {
	e, ok := err.(*APIError)
	if ok {
		*target = e
	}
	return ok
}
