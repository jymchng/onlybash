package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/runtime"
)

// "Always" for a host goes into the person's settings, "this session" does not.
func TestApproveHost(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	srv, _ := newTestAPI(t)
	modes := runtime.NewModes()
	srv.SetModes(modes)
	h := srv.Handler()
	for _, c := range []struct {
		host   string
		always bool
	}{{"once.test", false}, {"always.test", true}} {
		if !modes.RefuseHost("ses_1", c.host) {
			t.Fatal("not refused")
		}
		id := modes.AutoBlocks("ses_1")[0].ID
		if rec := doReq(t, h, "POST", "/v1/sessions/ses_1/blocks/"+id+"/approve", map[string]any{"always": c.always}, nil); rec.Code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", c.host, rec.Code, rec.Body)
		}
		if modes.RefuseHost("ses_1", c.host) {
			t.Errorf("%s is still refused", c.host)
		}
	}
	s, err := config.LoadSettings()
	if err != nil || s.Sandbox == nil || strings.Join(s.Sandbox.Network.AllowedDomains, " ") != "always.test" {
		t.Errorf("settings: %+v %v", s.Sandbox, err)
	}
}
