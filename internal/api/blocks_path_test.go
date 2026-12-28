package api

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A yes to a closed path for the session holds for that session alone, "always"
// is a rule in the person's settings, and yesLasts "session" refuses it.
func TestApproveClosedPath(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	srv, _ := newTestAPI(t)
	modes := runtime.NewModes()
	srv.SetModes(modes)
	h := srv.Handler()
	dir := t.TempDir()
	for _, c := range []struct {
		name         string
		always, once bool
		code         int
	}{{"a", false, false, http.StatusNoContent}, {"b", false, true, http.StatusNoContent}, {"c", true, true, http.StatusConflict}, {"d", true, false, http.StatusNoContent}} {
		p := config.ClosedPath{Path: filepath.Join(dir, c.name), File: "settings.json", Session: c.once}
		modes.ListClosedPath("ses_1", p)
		id := modes.AutoBlocks("ses_1")[0].ID
		if rec := doReq(t, h, "POST", "/v1/sessions/ses_1/blocks/"+id+"/approve", map[string]any{"always": c.always}, nil); rec.Code != c.code {
			t.Fatalf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		if modes.PathAllowed("ses_1", p.Path) != (c.code == http.StatusNoContent) || modes.PathAllowed("ses_2", p.Path) {
			t.Errorf("%s: allowed in this session %t, in another %t", c.name, modes.PathAllowed("ses_1", p.Path), modes.PathAllowed("ses_2", p.Path))
		}
		saved := false
		for _, r := range config.PermissionRules("", nil) {
			saved = saved || r.List == "allow" && r.Rule == p.Rule()
		}
		if saved != (c.always && !c.once) {
			t.Errorf("%s: saved %t", c.name, saved)
		}
	}
}
