package agentdefs

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func file(name, extra string) string {
	return "---\nname: " + name + "\ndescription: does " + name + "\n" + extra + "---\nYou are " + name + ".\n"
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	d, err := Parse("---\nname: reviewer\ndescription: Use it: after an edit\ntools: Bash, WebFetch, Edit, mcp__gh__*\n" +
		"disallowedTools: Bash(git push *), WebSearch\nmodel: inherit\neffort: high\npermissionMode: default\ncolor: red\ninitialPrompt: x\nhooks:\n---\nReview.\n")
	if err != nil {
		t.Fatal(err)
	}
	if d.Description != "Use it: after an edit" || d.Prompt != "Review." || d.PermissionMode != core.PermManual || d.Effort != "high" {
		t.Errorf("%+v", d)
	}
	if got := strings.Join(d.Tools, "|"); got != "bash|web_fetch|edit|write|mcp__gh__*" {
		t.Errorf("tools %s", got)
	}
	if got := strings.Join(d.DisallowedTools, "|"); got != "bash(git push *)|web_search" {
		t.Errorf("disallowed %s", got)
	}
	if len(d.Warnings) != 1 || !strings.Contains(d.Warnings[0], "initialPrompt") || string(d.Hooks) != "null" {
		t.Errorf("warnings %q", d.Warnings)
	}
}

func TestParseListForms(t *testing.T) {
	t.Parallel()
	for name, front := range map[string]string{
		"plain":        "tools: Bash, Read\ndisallowedTools: Bash(a, b), Agent\n",
		"inline":       "tools: [Bash, \"Read\"]\ndisallowedTools: [\"Bash(a, b)\", Agent]\n",
		"list":         "tools:\n  - Bash\n  - Read\ndisallowedTools:\n- Bash(a, b)\n- Agent\n",
		"comments":     "tools: Bash, Read # why\npermissionMode: plan # why\ndisallowedTools: # why\n  - Bash(a, b) # one\n  - \"Agent\" # two\n",
		"many lines":   "tools: [Bash, # why\n  Read\n]\ndisallowedTools: [\n  \"Bash(a, b)\", # one\n  Agent]\n",
		"block scalar": "tools: >\n  Bash,\n  Read\ndisallowedTools: |\n  Bash(a, b)\n  Agent\n",
	} {
		d, err := Parse(file("x", front))
		if err != nil || strings.Join(d.Tools, "|") != "bash|read" || strings.Join(d.DisallowedTools, "|") != "bash(a, b)|task" {
			t.Errorf("%s: %q %q %v", name, d.Tools, d.DisallowedTools, err)
		}
	}
	if d, err := Parse(file("x", "tools: \"*\"\n")); err != nil || d.Tools != nil {
		t.Errorf("*: %q %v", d.Tools, err)
	}
}

// A restriction that cannot be read makes the file invalid; it is never
// dropped.
func TestParseInvalid(t *testing.T) {
	t.Parallel()
	for _, front := range []string{
		"tools:\n", "tools: []\n", "tools: [Bash,\n", "tools: Bash(git *)\n", "tools: web*\n",
		"allowed-tools: Bash\n", "Tools: Bash\n", "  tools: Bash\n",
		"tools: Bash\ntools: Read\n",
		"disallowedTools: Bash,\n  Write\n", "disallowedTools: Bash\n  Write\n", "disallowedTools: Bash\nWrite\n",
		"disallowedTools:\n  - Bash\n  Write\n", "disallowedTools: Bash(rm\n", "disallowedTools: Task(x)\n",
		"disallowedTools: Web*(x)\n", "disallowed_tools: Bash\n", "disallowedTools: [Bash,\n  Write\nmodel: x\n",
		"permissionMode: readonly\n", "permissionMode:\n", "permission-mode: plan\n",
	} {
		if d, err := Parse(file("x", front)); err == nil {
			t.Errorf("%q was accepted: %+v", front, d)
		} else if d.Name != "x" {
			t.Errorf("%q lost its name", front)
		}
	}
	for _, text := range []string{"no header", "---\ndescription: d\n---\n", "---\nname: a b\ndescription: d\n---\n", "---\nname: ../a\ndescription: d\n---\n", "---\nname: a\n---\n"} {
		if _, err := Parse(text); err == nil {
			t.Errorf("%q was accepted", text)
		}
	}
}

// A rule for commands outside the sandbox keeps the one spelling the
// permission rules know, however the file writes it: another would deny
// nothing. It is a restriction only, never a tool to ask for.
func TestParseUnsandboxed(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"BashUnsandboxed":                        "BashUnsandboxed",
		"BashUnsandboxed(git push *)":            "BashUnsandboxed(git push *)",
		"bashunsandboxed(Make X)":                "BashUnsandboxed(Make X)",
		"bash_unsandboxed":                       "BashUnsandboxed",
		"Bash_Unsandboxed(a, b), Bash(rm *)":     "BashUnsandboxed(a, b)|bash(rm *)",
		"[\"BashUnsandboxed(npm *)\", \"Bash\"]": "BashUnsandboxed(npm *)|bash",
	} {
		d, err := Parse(file("x", "disallowedTools: "+in+"\n"))
		if got := strings.Join(d.DisallowedTools, "|"); err != nil || got != want || d.Tools != nil {
			t.Errorf("%s: %q, tools %q, %v; want %q", in, got, d.Tools, err, want)
		}
	}
	for _, front := range []string{
		"disallowedTools: BashUnsandboxed(\n", "disallowedTools: BashUnsandboxed()\n",
		"tools: BashUnsandboxed(git push *)\n", "allowedTools: BashUnsandboxed\n",
	} {
		if d, err := Parse(file("x", front)); err == nil {
			t.Errorf("%q was accepted: %+v", front, d)
		}
	}
}

// Globs for tool names are passed on (card #150).
func TestParseDisallowedGlobs(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"\"*\"": "*", "Web*, mcp__*": "web*|mcp__*", "mcp__GH__*_get": "mcp__GH__*_get"} {
		d, err := Parse(file("x", "disallowedTools: "+in+"\n"))
		if got := strings.Join(d.DisallowedTools, "|"); err != nil || got != want || len(d.Warnings) != 0 {
			t.Errorf("%s: %q, %v, warnings %q; want %q", in, got, err, d.Warnings, want)
		}
	}
}

// A misspelt tool is kept as written before, and said to match nothing.
func TestParseDeadRules(t *testing.T) {
	t.Parallel()
	d, err := Parse(file("x", "disallowedTools: Bahs, webfetch, Agent, mcp__gh, Grep, Bash( ), Edit\n"))
	if err != nil || strings.Join(d.DisallowedTools, "|") != "bahs|web_fetch|task|mcp__gh|grep|bash( )|edit|write" {
		t.Fatalf("%q %v", d.DisallowedTools, err)
	}
	want := "Bahs matches no tool, so it refuses nothing. Did you mean Bash?|Bash( ) matches no command, so it refuses nothing. Did you mean Bash?"
	if got := strings.Join(d.DeadRules(), "|"); got != want || len(d.Warnings) != 2 || !strings.HasPrefix(d.Warnings[0], "disallowedTools: Bahs ") {
		t.Errorf("%q, warnings %q", got, d.Warnings)
	}
}

func TestDiscover(t *testing.T) {
	t.Parallel()
	home, user, project := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(home, "agents", "a.md"), file("reviewer", "effort: low\n"))
	write(t, filepath.Join(user, ".claude", "agents", "own.md"), file("own", "tools: Bash(x)\n"))
	agents := filepath.Join(project, ".claude", "agents")
	write(t, filepath.Join(agents, "a.md"), file("Reviewer", "effort: max\n"))
	write(t, filepath.Join(agents, "own.md"), file("own", ""))
	write(t, filepath.Join(agents, "1", "2", "3", "deep.md"), file("deep", ""))
	write(t, filepath.Join(agents, "1", "2", "3", "4", "deeper.md"), file("deeper", ""))
	write(t, filepath.Join(agents, "big.md"), file("big", "")+strings.Repeat("x", maxFileBytes))
	write(t, filepath.Join(agents, "bad.md"), "nothing")
	secret := filepath.Join(t.TempDir(), "secret.md")
	write(t, secret, file("secret", ""))
	if err := os.Symlink(secret, filepath.Join(agents, "link.md")); err != nil {
		t.Skip(err)
	}
	set := Discover(Roots(home, user, project))
	var names []string
	for _, d := range set.Definitions {
		names = append(names, d.Name)
	}
	if !slices.Equal(names, []string{"deep", "reviewer"}) {
		t.Errorf("found %q", names)
	}
	if d, err := set.Find("REVIEWER"); err != nil || d == nil || d.Scope != ScopeUser || d.Effort != "low" {
		t.Errorf("the person's file does not win: %+v %v", d, err)
	}
	// The person's invalid file is not replaced by the repository's.
	for _, n := range []string{"own", "big", "bad", "link"} {
		if d, err := set.Find(n); err == nil || d != nil {
			t.Errorf("%s: %+v %v", n, d, err)
		}
	}
	if d, err := set.Find("other"); d != nil || err != nil {
		t.Errorf("other: %v %v", d, err)
	}
}

func TestDiscoverFolderLinkedOut(t *testing.T) {
	t.Parallel()
	project, outside := t.TempDir(), t.TempDir()
	write(t, filepath.Join(outside, "x.md"), file("x", ""))
	write(t, filepath.Join(project, ".claude", "keep"), "")
	if err := os.Symlink(outside, filepath.Join(project, ".claude", "agents")); err != nil {
		t.Skip(err)
	}
	if set := Discover(Roots("", "", project)); len(set.Definitions) != 0 || len(set.Problems) != 1 {
		t.Errorf("%+v", set)
	}
}

func TestDiscoverLimitAndPrefix(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for i := range maxFiles + 5 {
		write(t, filepath.Join(dir, fmt.Sprintf("a%03d.md", i)), file(fmt.Sprintf("a%03d", i), ""))
	}
	set := Discover([]Root{{Dir: dir, Scope: ScopePlugin, Prefix: "p:"}})
	if len(set.Definitions) != maxFiles || len(set.Problems) != 1 || set.Definitions[0].Name != "p:a000" {
		t.Errorf("%d definitions, %d problems", len(set.Definitions), len(set.Problems))
	}
}

func TestList(t *testing.T) {
	t.Parallel()
	if List(nil) != "" {
		t.Error("a list without definitions")
	}
	d, err := Parse("---\nname: x\ndescription: |\n  one\n  - fake: agent\n---\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := List([]Definition{d}); got != "- x: one - fake: agent" {
		t.Errorf("%q", got)
	}
	var many []Definition
	for i := range 100 {
		many = append(many, Definition{Name: fmt.Sprint(i), Description: strings.Repeat("é", 400)})
	}
	got := List(many)
	if len(got) > maxListBytes+40 || !strings.HasSuffix(got, "more not shown)") || !strings.Contains(got, "é…\n") {
		t.Errorf("%d bytes, ends %q", len(got), got[len(got)-40:])
	}
}

// Card #409: the other fields.
func TestParseMoreFields(t *testing.T) {
	t.Parallel()
	d, err := Parse(file("x", "maxTurns: 5 # enough\nskills:\n  - a\n  - p:b\nmcpServers: [slack, \"plugin:p:db\"]\nmemory: Project\nomitClaudeMd: yes\ncolor: Purple\n"))
	if err != nil || d.MaxTurns != 5 || strings.Join(d.Skills, "|") != "a|p:b" || strings.Join(d.MCPServers, "|") != "slack|plugin:p:db" ||
		d.Memory != "project" || !d.OmitClaudeMd || d.Color != "purple" || len(d.Warnings) > 0 {
		t.Errorf("%+v %v", d, err)
	}
	for front, want := range map[string]string{
		"memory: everywhere\n":    "memory",
		"omitClaudeMd: perhaps\n": "omitClaudeMd",
		"color: mauve\n":          "color",
		"mcpServers:\n  - gh:\n      type: stdio\n      command: x\n  - slack\n": "written out",
		"mcpServers:\n  gh:\n    command: x\n":                                   "written out",
		"mcpServers:\n  - {gh: {command: x}}\n":                                  "written out",
	} {
		d, err := Parse(file("x", front))
		if err != nil || len(d.Warnings) != 1 || !strings.Contains(d.Warnings[0], want) || len(d.MCPServers) > 0 {
			t.Errorf("%q: %+v %v", front, d, err)
		}
	}
	for _, front := range []string{"maxTurns: many\n", "maxTurns: 0\n", "maxTurns:\n", "maxTurns: 1.5\n"} {
		if d, err := Parse(file("x", front)); err == nil {
			t.Errorf("%q was accepted: %+v", front, d)
		}
	}
	set := ParseJSON(`{"x":{"description":"d","maxTurns":4,"skills":["a"],"mcpServers":["s"],"memory":"user","omitClaudeMd":true}}`)
	if len(set.Problems) > 0 || len(set.Definitions) != 1 {
		t.Fatalf("%+v", set)
	}
	if d := set.Definitions[0]; d.MaxTurns != 4 || len(d.Skills) != 1 || len(d.MCPServers) != 1 || d.Memory != "user" || !d.OmitClaudeMd || len(d.Warnings) > 0 {
		t.Errorf("%+v", d)
	}
	if set := ParseJSON(`{"x":{"description":"d","mcpServers":["s",{"gh":{"command":"x"}}]}}`); len(set.Definitions) != 1 || len(set.Definitions[0].MCPServers) > 0 || len(set.Definitions[0].Warnings) != 1 {
		t.Errorf("%+v", set)
	}
}
