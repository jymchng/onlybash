package api

import (
	"net/http"
	"os"
	"path/filepath"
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

// Card #488: a host that was listed before the settings closed all others can
// no longer be allowed, for the session or for always, and says why.
func TestApproveHostClosed(t *testing.T) {
	for _, key := range []string{"strictAllowlist", "allowManagedDomainsOnly"} {
		home := t.TempDir()
		t.Setenv("ONLYBASH_HOME", home)
		t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
		srv, _ := newTestAPI(t)
		modes := runtime.NewModes()
		srv.SetModes(modes)
		h := srv.Handler()
		modes.RefuseHost("ses_1", "new.test")
		if err := os.WriteFile(config.ManagedSettingsPath(), []byte(`{"sandbox":{"network":{"`+key+`":true}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if rec := doReq(t, h, "GET", "/v1/sessions/ses_1/blocks", nil, nil); !strings.Contains(rec.Body.String(), key) || strings.Contains(rec.Body.String(), `"approvable":true`) {
			t.Errorf("listed as %s", rec.Body)
		}
		id := modes.AutoBlocks("ses_1")[0].ID
		for _, always := range []bool{false, true} {
			if rec := doReq(t, h, "POST", "/v1/sessions/ses_1/blocks/"+id+"/approve", map[string]any{"always": always}, nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), key) {
				t.Errorf("%s, always %t: %d %s", key, always, rec.Code, rec.Body)
			}
		}
		if _, err := os.Stat(config.SettingsPath()); err == nil {
			t.Error("the settings were written")
		}
	}
}

// A host that a run refused for good stays refused, also when only that run's
// --settings close the hosts, and nothing is written.
func TestApproveHostClosedByTheRun(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	srv, _ := newTestAPI(t)
	modes := runtime.NewModes()
	srv.SetModes(modes)
	modes.ListClosedHost("ses_1", "new.test", "sandbox.network.strictAllowlist in --settings")
	id := modes.AutoBlocks("ses_1")[0].ID
	for _, always := range []bool{false, true} {
		if rec := doReq(t, srv.Handler(), "POST", "/v1/sessions/ses_1/blocks/"+id+"/approve", map[string]any{"always": always}, nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "strictAllowlist in --settings") {
			t.Errorf("always %t: %d %s", always, rec.Code, rec.Body)
		}
	}
	if _, err := os.Stat(config.SettingsPath()); err == nil {
		t.Error("the settings were written")
	}
}
