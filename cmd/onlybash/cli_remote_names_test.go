package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// session list shows names, and when several sessions of a host match, the
// ids are shown as they have to be written (card #322).
func TestRemoteSessionNamesAndIDs(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	daemon := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out := map[string]any{}
		switch r.URL.Path {
		case "/v1/remote/hosts":
			out["hosts"] = []map[string]any{{"name": "box"}}
		case "/v1/sessions":
			out["sessions"] = []core.Session{{ID: "box:ses_1", Title: "scout", AgentID: "agt_1", Remote: &core.RemoteRef{Host: "box", SessionID: "ses_1"}},
				{ID: "box:ses_2", Title: "scout two", Remote: &core.RemoteRef{Host: "box", SessionID: "ses_2"}}, {ID: "ses_3"}}
		case "/v1/remote/hosts/box/v1/sessions":
			out["sessions"] = []core.Session{{ID: "ses_1", Title: "scout"}, {ID: "ses_2", Title: "scout two"}}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer daemon.Close()
	var out, errb bytes.Buffer
	if code := sessionList([]string{"--server", daemon.URL}, &out, &errb); code != exitOK {
		t.Fatal(errb.String())
	}
	if s := out.String(); !strings.Contains(s, "NAME") || !strings.Contains(s, "scout two") {
		t.Fatalf("no names:\n%s", s)
	}
	for what, run := range map[string]func() int{
		"logs": func() int { return runLogs([]string{"--server", daemon.URL, "box:scout"}, &out, &errb) },
		"rm":   func() int { return runRm([]string{"--server", daemon.URL, "box:scout"}, &out, &errb) },
	} {
		errb.Reset()
		if code := run(); code == exitOK || !strings.Contains(errb.String(), "box:ses_1") || !strings.Contains(errb.String(), "box:ses_2") {
			t.Fatalf("%s: %q", what, errb.String())
		}
	}
}
