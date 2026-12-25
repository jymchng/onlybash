package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

func TestExtensionsEndpoints(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	proj := t.TempDir()
	skillDir := filepath.Join(proj, ".claude", "skills", "review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: review\ndescription: Review a diff\n---\nLook hard.\n"), 0o644)
	_ = os.WriteFile(filepath.Join(proj, ".mcp.json"), []byte(`{"mcpServers":{"repo":{"command":"definitely-not-a-binary"}}}`), 0o644)

	get := func(t *testing.T, local bool, path string, out any) {
		t.Helper()
		srv, err := New(context.Background(), testConfig(t), Options{Version: "test", LocalProjects: local})
		if err != nil {
			t.Fatal(err)
		}
		defer srv.Close()
		ts := httptest.NewServer(srv.Handler())
		defer ts.Close()
		resp, err := http.Get(ts.URL + path + "?project_dir=" + url.QueryEscape(proj))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", path, resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}

	var sk api.SkillList
	bundled := len(skills.WithBundled(nil, nil)) + 1 // and the workflow /deep-research
	get(t, true, "/v1/skills", &sk)
	// The project's own "review" takes the bundled one's place.
	if len(sk.Skills) != bundled || sk.Skills[0].Name != "review" || sk.Skills[0].Scope != "project" || sk.Skills[1].Scope != "bundled" {
		t.Fatalf("skills %+v", sk)
	}

	// Started below the top of a repository: its skills and commands count.
	top := proj
	proj = filepath.Join(top, "pkg", "a")
	for _, d := range []string{filepath.Join(top, ".git"), filepath.Join(top, ".claude", "commands", "api"), proj} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.WriteFile(filepath.Join(top, ".claude", "commands", "api", "check.md"), []byte("Check $ARGUMENTS\n"), 0o644)
	sk = api.SkillList{}
	get(t, true, "/v1/skills", &sk)
	// The bundled ones come last.
	if len(sk.Skills) != bundled+1 || sk.Skills[2].Scope != "bundled" || sk.Skills[0].Name != "api:check" || sk.Skills[0].Description != "Check $ARGUMENTS" || sk.Skills[1].Name != "review" || len(sk.Problems) != 0 {
		t.Fatalf("from pkg/a: %+v", sk)
	}
	proj = top

	var servers api.MCPList
	get(t, true, "/v1/mcp", &servers)
	if len(servers.Servers) != 1 || servers.Servers[0].State != mcp.StateNeedsApproval {
		t.Fatalf("mcp %+v", servers)
	}

	// A shared server ignores the caller's project directory.
	sk = api.SkillList{}
	get(t, false, "/v1/skills", &sk)
	if len(sk.Skills) != bundled || sk.Skills[0].Scope != "bundled" {
		t.Fatalf("shared server read the project: %+v", sk)
	}
	servers = api.MCPList{}
	get(t, false, "/v1/mcp", &servers)
	if len(servers.Servers) != 0 {
		t.Fatalf("shared server read .mcp.json: %+v", servers)
	}
}

func TestProjectDirValidation(t *testing.T) {
	t.Parallel()
	x := newExtensions("t", true)
	dir := t.TempDir()
	for in, want := range map[string]string{dir: dir, "relative/path": "", "": "", filepath.Join(dir, "missing"): ""} {
		if got := x.projectDir(in); got != want {
			t.Errorf("projectDir(%q)=%q want %q", in, got, want)
		}
	}
	if (&extensions{}).projectDir(dir) != "" {
		t.Error("projectDir honoured without localProjects")
	}
}
