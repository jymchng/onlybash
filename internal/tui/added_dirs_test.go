package tui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/skills"
)

// Card #466: /add-dir asks for the skills and agents again, with the folder,
// and the menus say which folder something is from.
func TestAddDirBringsSkills(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+" "+strings.Join(r.URL.Query()["add_dir"], " "))
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "cli")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	o := plainOpts()
	o.Client = client.New(srv.URL)
	m := newModel(o)
	m.width, m.height = 100, 40
	cmd := m.addDirCommand(dir)
	if cmd == nil {
		t.Fatal("nothing is asked")
	}
	drain(t, cmd)
	got := strings.Join(asked, "\n")
	for _, want := range []string{"/v1/skills " + dir, "/v1/agent-definitions " + dir} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if c := skillCommands([]skills.Skill{{Name: "cli:verify", Description: "d", Scope: skills.ScopeProject, Added: dir, UserInvocable: true}}); len(c) != 1 || c[0].Description != "d (from cli)" {
		t.Errorf("%+v", c)
	}
	m.agentDefs = []agentdefs.Definition{{Name: "rev", Description: "d", Scope: agentdefs.ScopeProject, Added: dir}}
	if l := m.mentionTargets("@rev"); len(l) == 0 || l[0].Description != "d (from cli)" {
		t.Errorf("%+v", l)
	}
}
