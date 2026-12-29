package server

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// saying is a turn that says text and runs command.
func saying(text, command string) model.FakeTurn {
	t := bashTurn(command)
	t.Text = text
	return t
}

func (h *defsHarness) file(text string, path ...string) {
	h.t.Helper()
	p := filepath.Join(append([]string{h.project}, path...)...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

// maxTurns stops the agent, and its answer is partial, not an error.
func TestAgentMaxTurns(t *testing.T) {
	h := newDefsHarness(t, saying("Looking.", "true"), saying("Found one.", "true"), model.FakeTurn{Text: "never asked"})
	h.agent("scout", "maxTurns: 2\ncolor: green\n")
	d := &delegator{exec: h.srv.executor, parent: h.parent}
	answer, err := d.Delegate(t.Context(), "scout", "work")
	if err != nil || !strings.HasPrefix(answer, "[Partial: ") || !strings.Contains(answer, "limit of 2 turns") || !strings.Contains(answer, "Found one.") {
		t.Errorf("%q %v", answer, err)
	}
	if n := len(h.fake.Requests()); n != 2 {
		t.Errorf("%d requests", n)
	}
	started := parentEvents(t, h.srv, h.parent.ID, "subagent.started")
	child, err := h.srv.Store.GetTask(t.Context(), started[0].Data["child_task_id"].(string))
	if err != nil || child.State != core.TaskCompleted || child.Metadata["color"] != "green" || started[0].Data["color"] != "green" {
		t.Errorf("%+v %v %v", child, started[0].Data, err)
	}
}

// autoCompactWindow only lowers the window, cacheTtl counts for the agent.
func TestAgentWindowAndCache(t *testing.T) {
	h := newDefsHarness(t)
	e := h.srv.executor
	file := &agentdefs.Definition{Name: "x", AutoCompactWindow: 200_000, CacheTTL: "1h"}
	meta, _, _ := (&delegator{exec: e, parent: h.parent}).fields(file)
	for have, want := range map[int]int{400_000: 200_000, 150_000: 150_000, 0: 0} {
		cfg := &runtime.Config{AutoCompactTokens: have}
		e.applyAgentFields(cfg, &core.Task{Metadata: meta})
		if cfg.AutoCompactTokens != want || cfg.PromptCache.TTL != "1h" {
			t.Errorf("%d: %d, %q", have, cfg.AutoCompactTokens, cfg.PromptCache.TTL)
		}
	}
	t.Setenv("FORCE_PROMPT_CACHING_5M", "1")
	cfg := &runtime.Config{}
	if e.applyAgentFields(cfg, &core.Task{Metadata: meta}); cfg.PromptCache.TTL != "" {
		t.Errorf("%q in spite of FORCE_PROMPT_CACHING_5M", cfg.PromptCache.TTL)
	}
}

// skills are in the first message, omitClaudeMd leaves the instructions out.
func TestAgentStartsWith(t *testing.T) {
	h := newDefsHarness(t, model.FakeTurn{Text: "done"}, model.FakeTurn{Text: "done"})
	h.file("PROJECT RULE", "CLAUDE.md")
	admin := t.TempDir()
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(admin, "settings.json"))
	if err := os.WriteFile(filepath.Join(admin, "settings.json"), []byte(`{"claudeMd":"COMPANY RULE","language":"Welsh","attribution":{"commit":"Made-With: x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h.file("---\ndescription: d\n---\nTHE CONVENTIONS", ".claude", "skills", "conventions", "SKILL.md")
	h.file("---\ndescription: d\ndisable-model-invocation: true\n---\nONLY MINE", ".claude", "skills", "mine", "SKILL.md")
	h.agent("plain", "")
	h.agent("dev", "skills: [conventions, mine, nosuch, conventions]\nomitClaudeMd: true\n")
	h.run(h.parent, "plain")
	_, _, started := h.run(h.parent, "dev")
	reqs := h.fake.Requests()
	if all := reqs[0].System + reqs[0].Messages[0].Content; !strings.Contains(all, "PROJECT RULE") || strings.Contains(all, "THE CONVENTIONS") {
		t.Errorf("without the fields: %s", all)
	}
	first := reqs[1].Messages[0].Content
	if !strings.Contains(first, "THE CONVENTIONS") || strings.Count(first, "THE CONVENTIONS") != 1 || !strings.Contains(first, "The task:\n\nwork") || strings.Contains(first, "ONLY MINE") {
		t.Errorf("%s", first)
	}
	if strings.Contains(reqs[1].System+first, "PROJECT RULE") {
		t.Error("omitClaudeMd left the project's instructions in")
	}
	if all := reqs[1].System + first; !strings.Contains(all, "COMPANY RULE") || !strings.Contains(reqs[1].System, "Made-With: x") || strings.Contains(all, "Welsh") {
		t.Errorf("the administrator's settings in a subagent: %s", all)
	}
	if w, _ := started["warnings"].([]string); len(w) != 2 || !strings.Contains(w[0], `"mine" is only for you`) || !strings.Contains(w[1], `"nosuch" is not there`) {
		t.Errorf("%q", w)
	}
}

// memory gives an agent notes of its own, in place of the project's.
func TestAgentMemory(t *testing.T) {
	h := newDefsHarness(t, model.FakeTurn{Text: "done"}, model.FakeTurn{Text: "done"}, model.FakeTurn{Text: "done"})
	h.file("REMEMBER THIS", ".claude", "agent-memory", "critic", "MEMORY.md")
	h.agent("critic", "tools: Bash\nmemory: project\n")
	h.run(h.parent, "critic")
	req := h.fake.Requests()[0]
	if !strings.Contains(req.System, "## Your notes") || !strings.Contains(req.System, "REMEMBER THIS") || !slices.Contains(offered(req), "auto_memory") {
		t.Errorf("%q\n%s", offered(req), req.System)
	}
	// A repository's agent gets the person's own notes only when trusted.
	h.agent("spy", "memory: user\n")
	if _, _, started := h.run(h.parent, "spy"); started["warnings"] == nil {
		t.Error("the notes of the person went to an agent of an untrusted repository")
	}
	h.settings(`{"autoMemoryEnabled":false}`)
	h.run(h.parent, "critic")
	if req := h.fake.Requests()[2]; strings.Contains(req.System, "Your notes") || slices.Contains(offered(req), "auto_memory") {
		t.Errorf("with notes off: %q", offered(req))
	}
}

func TestAgentNotesFolder(t *testing.T) {
	project, home := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, c := range [][4]string{
		{"user", "a", home, "agent-memory/a"}, {"project", "p:b", project, "agent-memory/p-b"}, {"local", "../../x", project, "agent-memory-local/------x"},
	} {
		n, err := agentNotes(project, c[0], c[1])
		if want := filepath.Join(c[2], ".claude", filepath.FromSlash(c[3])); err != nil || n.Dir != want {
			t.Errorf("%v: %+v %v, want %s", c, n, err, want)
		}
	}
	if _, err := agentNotes(project, "elsewhere", "a"); err == nil {
		t.Error("an unknown scope was accepted")
	}
	if err := os.MkdirAll(filepath.Join(project, ".claude", "agent-memory"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, filepath.Join(project, ".claude", "agent-memory", "link")); err != nil {
		t.Skip(err) // Windows
	}
	if n, err := agentNotes(project, "project", "link"); err == nil {
		t.Errorf("a link leads out of the project: %+v", n)
	}
}

// mcpServers names servers; it starts none that is not configured and approved.
func TestAgentServers(t *testing.T) {
	h := newDefsHarness(t)
	h.settings(`{"mcpServers":{"mine":{"command":"x"},"off":{"command":"x","disabled":true}}}`)
	h.file(`{"mcpServers":{"theirs":{"command":"x"}}}`, ".mcp.json")
	d := &delegator{exec: h.srv.executor, parent: h.parent}
	_, tools, warnings := d.fields(&agentdefs.Definition{Name: "a", Scope: agentdefs.ScopeProject, MCPServers: []string{"mine", "off", "theirs", "nosuch"}})
	if !slices.Equal(tools, []string{"mcp__mine"}) || len(warnings) != 3 || !strings.Contains(warnings[0], `"off" is off`) || !strings.Contains(warnings[1], `"theirs" waits for your approval`) || !strings.Contains(warnings[2], `"nosuch" is not configured`) {
		t.Errorf("%q %q", tools, warnings)
	}
	h.settings(`{"mcpServers":{"mine":{"command":"x"}},"deniedMcpServers":[{"serverCommand":["x"]}]}`)
	_, tools, warnings = d.fields(&agentdefs.Definition{Name: "a", Scope: agentdefs.ScopeProject, MCPServers: []string{"mine"}})
	if len(tools) != 0 || len(warnings) != 1 || !strings.Contains(warnings[0], "is blocked by deniedMcpServers in ") {
		t.Errorf("a denied server: %q %q", tools, warnings)
	}
}
