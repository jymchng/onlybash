package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func TestNameOfASessionRenamedOnItsHost(t *testing.T) {
	mirror := func(id, host, name, there string) core.Session {
		return core.Session{ID: id, Title: name, Remote: &core.RemoteRef{Host: host, SessionID: there}}
	}
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{"agents": []any{}}
		switch r.URL.Path {
		case "/v1/remote/hosts/box/v1/sessions":
			out = map[string]any{"sessions": []core.Session{{ID: "ses_1", Title: "newname"}, {ID: "ses_2", Title: "other"}}}
		case "/v1/sessions":
			out = map[string]any{"sessions": []core.Session{mirror("box:ses_1", "box", "demo", "ses_1"), mirror("far:ses_2", "far", "far one", "ses_2"),
				mirror("box:a", "box", "twice", "ses_1"), mirror("box:b", "box", "twice", "ses_2")}}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer daemon.Close()
	c := client.New(daemon.URL).Rebase("/v1/remote/hosts/box")
	for name, want := range map[string]string{"demo": "ses_1", "newname": "ses_1", "far one": "", "twice": "", "nothing": ""} {
		s, err := resolveAttachment(t.Context(), c, name)
		if want == "" && err == nil || want != "" && (err != nil || s.ID != want) {
			t.Errorf("%q: %+v %v, want %q", name, s, err, want)
		}
	}
}
