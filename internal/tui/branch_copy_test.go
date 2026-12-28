package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #487: a branch says what it is a copy of, and in which mode.
func TestBranchSaysWhatItCopies(t *testing.T) {
	c, sent := forkServer(t)
	m := newModel(plainOpts())
	m.opts.Client, m.opts.AgentID, m.sessionID = c, "agt_1", "ses_1"
	m.opts.Permission = core.PermAcceptEdits
	mm := update(t, m, m.branchCommand("try")())
	p := sent()["PATCH /v1/sessions/ses_2"]
	if _, set := p["background"]; mm.sessionID != "ses_2" || p["copy_of"] != "ses_1" || p["permission_mode"] != "acceptEdits" || set {
		t.Errorf("in %s, session %v", mm.sessionID, p)
	}
}

func TestSubtaskWithoutAConversation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"error":{"code":"conflict","message":"there is no conversation yet"}}`))
	}))
	t.Cleanup(srv.Close)
	m := newModel(plainOpts())
	m.opts.Client, m.sessionID = client.New(srv.URL), "ses_1"
	mm := update(t, m, m.subtaskCommand("count")())
	if h := strings.Join(mm.history, ""); !strings.Contains(h, "There is no conversation to give along yet: send a message first.") || strings.Contains(h, "Could not start it") {
		t.Error(h)
	}
}

func TestABranchIsNotInTasks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"sessions":[{"id":"ses_b","copy_of":"ses_1","branched":true}]}`))
	}))
	t.Cleanup(srv.Close)
	if list, err := fetchCopies(context.Background(), client.New(srv.URL), "ses_1"); err != nil || len(list) != 0 {
		t.Errorf("%+v, %v", list, err)
	}
}
