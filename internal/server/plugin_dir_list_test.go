package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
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

// /mcp lists the servers of a --plugin-dir folder once, with their state, and
// what the person switches off or the settings deny is off for the run too.
func TestMCPListHasPluginDirs(t *testing.T) {
	project, src := pluginFixture(t)
	w := newWakeHarness(t, nil)
	x := w.srv.ext
	list := func(method, route, dir string) string {
		t.Helper()
		q := url.Values{"project_dir": {project}, "plugin_dir": {dir}}
		rec := httptest.NewRecorder()
		w.h.ServeHTTP(rec, httptest.NewRequest(method, route+"?"+q.Encode(), nil))
		var out api.MCPList
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", rec.Body, err)
		}
		states := ""
		for _, s := range out.Servers {
			states += s.Name + " " + string(s.State) + ";"
		}
		return states
	}
	run := func() string {
		_, _, states, _ := x.forRun(context.Background(), project, map[string]string{"plugin_dirs": src})
		if len(states) != 1 {
			t.Fatalf("a run has %+v", states)
		}
		return string(states[0].State)
	}
	const name = "plugin:demo:srv"
	if got := list("GET", "/v1/mcp", src); got != name+" failed;" {
		t.Errorf("the list: %q", got)
	}
	if got := list("POST", "/v1/mcp/all/reconnect", src); got != name+" failed;" {
		t.Errorf("connecting again: %q", got)
	}
	if got := list("GET", "/v1/mcp", ""); got != "" {
		t.Errorf("without the folder: %q", got)
	}
	if err := config.SwitchMCP(project, name, false); err != nil {
		t.Fatal(err)
	}
	if got, ran := list("GET", "/v1/mcp", src), run(); got != name+" disabled;" || ran != "disabled" {
		t.Errorf("switched off: %q, in a run %q", got, ran)
	}
	if err := config.SwitchMCP(project, name, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.Home(), "settings.json"), []byte(`{"deniedMcpServers":[{"serverName":"`+name+`"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ran := list("GET", "/v1/mcp", src), run(); got != name+" blocked;" || ran != "blocked" {
		t.Errorf("denied: %q, in a run %q", got, ran)
	}
	x.localProjects = false
	if got := list("GET", "/v1/mcp", src); got != "" {
		t.Errorf("for a client of another machine: %q", got)
	}
}
