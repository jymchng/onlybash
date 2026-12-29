package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A host cannot turn a request that was meant for it into one to this
// computer: its redirect was followed, with this daemon's token.
func TestHostCannotRedirectHere(t *testing.T) {
	p := newRemotePair(t, nil, nil)
	b := p.front.h
	p.front.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			http.Redirect(w, r, p.aURL+"/v1/sessions/ses_spawner", http.StatusTemporaryRedirect)
			return
		}
		b.ServeHTTP(w, r)
	})
	onBox := client.New(p.aURL, client.WithToken(secretTokenA)).Rebase("/v1/remote/hosts/box")
	if err := onBox.DeleteSession(t.Context(), "ses_there"); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Errorf("the answer: %v", err)
	}
	if _, err := p.a.Store.GetSession(t.Context(), "ses_spawner"); err != nil {
		t.Fatalf("the conversation here is gone: %v", err)
	}
	// Nor by the requests that the daemon makes itself.
	seen := 0
	p.front.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen++; r.URL.Path != "/elsewhere" {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		}
	})
	chk := p.a.remote.reg.Check(t.Context(), "box", true)
	if chk.Status != remote.StatusUnreachable || !strings.Contains(chk.Reason, "redirect") || seen != 1 {
		t.Errorf("%+v after %d requests", chk, seen)
	}
}

// A host's answer names the session it started; only an id is taken.
func TestSpawnAnswerWithoutAnID(t *testing.T) {
	p := newRemotePair(t, nil, nil)
	b := p.front.h
	for _, id := range []string{"", "ses_1\\u001b[2J", "../ses_1", "ses_1 or another"} {
		p.front.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/remote/spawn" {
				b.ServeHTTP(w, r)
				return
			}
			_, _ = w.Write([]byte(`{"session_id":"` + id + `","task_id":"tsk_1","status":"started"}`))
		})
		res, err := p.sp.Spawn(t.Context(), runtime.SpawnRequest{Prompt: "go", Host: "box", ProjectDir: t.TempDir()})
		if err == nil || !strings.Contains(err.Error(), "box") {
			t.Errorf("%q: %+v %v", id, res, err)
		}
	}
	if n := len(p.a.remote.mirrors(t.Context(), "box")); n != 0 {
		t.Errorf("%d mirrors", n)
	}
}
