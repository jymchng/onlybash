package server

import (
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The terminal offers what a run has: the commands and agents of a
// --plugin-dir folder too, on the person's own machine only.
func TestListsHavePluginDirs(t *testing.T) {
	project, src := pluginFixture(t)
	for name, text := range map[string]string{
		"agents/helper.md":   "---\nname: helper\ndescription: helps\n---\nHelp.",
		"workflows/audit.js": "export const meta = { name: 'audit', description: 'Audits', phases: [] }\nreturn 1",
	} {
		_ = os.MkdirAll(filepath.Join(src, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w := newWakeHarness(t, nil)
	list := func(route, dir string) string {
		q := url.Values{"project_dir": {project}}
		if dir != "" {
			q.Set("plugin_dir", dir)
		}
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, httptest.NewRequest("GET", route+"?"+q.Encode(), nil))
		return rec.Body.String()
	}
	for want, route := range map[string]string{`"demo:go"`: "/v1/skills", `"demo:audit"`: "/v1/skills", `"demo:helper"`: "/v1/agent-definitions"} {
		if got := list(route, src); strings.Count(got, `"name":`+want) != 1 {
			t.Errorf("%s: not once %s in %s", route, want, got)
		}
		if got := list(route, ""); strings.Contains(got, want) {
			t.Errorf("%s has %s without the folder", route, want)
		}
	}
	w.srv.ext.localProjects = false
	if got := list("/v1/skills", src) + list("/v1/agent-definitions", src); strings.Contains(got, "demo:") {
		t.Errorf("for a client of another machine: %s", got)
	}
}
