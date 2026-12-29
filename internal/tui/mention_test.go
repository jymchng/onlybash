package tui

import (
	"os"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/filelist"
)

func TestActiveMention(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"@ma", "@ma", true},
		{"hello @ag", "@ag", true},
		{"hello@notmention", "", false},
		{"@done and more", "", false},
		{"no at sign", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := activeMention(c.in)
		if got != c.want || ok != c.ok {
			t.Fatalf("%q: got (%q,%v) want (%q,%v)", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestApplyMentionReplacesToken(t *testing.T) {
	t.Parallel()
	got := applyMention("summarise @ma", "@main.go")
	if got != "summarise @main.go " {
		t.Fatalf("got %q", got)
	}
	got = applyMention("hello @a", "@agt_1")
	if got != "hello @agt_1 " {
		t.Fatalf("got %q", got)
	}
}

func TestMentionTargetsFilters(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.knownAgents = []agentSummary{{ID: "agt_1", Name: "researcher", Model: "m", Mode: "autonomous"}}
	m.files = []string{"main.go", "README.md"}

	all := m.mentionTargets("@")
	if len(all) != 3 {
		t.Fatalf("want 3 targets, got %d", len(all))
	}
	agents := m.mentionTargets("@res")
	if len(agents) != 1 || agents[0].Token != "@researcher" {
		t.Fatalf("agent filter: %+v", agents)
	}
	files := m.mentionTargets("@main")
	if len(files) != 1 || files[0].Token != "@main.go" || files[0].Kind != "file" {
		t.Fatalf("file filter: %+v", files)
	}
}

func TestMentionMenuRendersCursor(t *testing.T) {
	t.Parallel()
	st := newStyles(true)
	got := mentionMenu([]mention{
		{Token: "@researcher", Description: "agent"},
		{Token: "@main.go", Description: "file"},
	}, 0, 80, st)
	if !strings.Contains(got, "❯") || !strings.Contains(got, "@researcher") {
		t.Fatalf("got %q", got)
	}
}

func TestSelectedMention(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.knownAgents = []agentSummary{{ID: "agt_1", Name: "alpha"}}
	m.input.SetValue("@al")
	m.mentionSel = 0
	if tok, ok := m.selectedMention(); !ok || tok != "@alpha" {
		t.Fatalf("got %q ok=%v", tok, ok)
	}
}

func TestWorkspaceFilesBounded(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, n := range []string{"a.txt", "b.txt", "c.txt"} {
		writeTestFile(t, dir+"/"+n, "x")
	}
	got := filelist.Mentionable(dir, 2, false)
	if len(got) != 2 {
		t.Fatalf("want 2, got %v", got)
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// "@" offers the agents defined in files.
func TestMentionAgentDefinitions(t *testing.T) {
	m := model{agentDefs: []agentdefs.Definition{{Name: "reviewer", Description: "Reviews a change", Scope: agentdefs.ScopeProject}}}
	got := m.mentionTargets("@rev")
	if len(got) != 1 || got[0].Token != "@reviewer" || got[0].Kind != "agent" || !strings.Contains(got[0].Description, "Reviews a change (project file)") {
		t.Fatalf("%+v", got)
	}
}
