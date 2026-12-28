package server

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// defsHarness is a server with an empty home, a project folder and a parent
// task that works in it.
type defsHarness struct {
	t       *testing.T
	srv     *Server
	fake    *model.Fake
	parent  *core.Task
	project string
	home    string // ONLYBASH_HOME
}

func newDefsHarness(t *testing.T, script ...model.FakeTurn) *defsHarness {
	t.Helper()
	h := &defsHarness{t: t, project: t.TempDir(), home: t.TempDir(), fake: model.NewFake(script)}
	t.Setenv("ONLYBASH_HOME", h.home)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(h.home, "managed.json"))
	t.Setenv("ONLYBASH_SUBAGENT_MODEL", "")
	srv, err := New(context.Background(), &config.Config{
		APIAddr: "127.0.0.1:0", MachineID: "machine-test", DataDir: t.TempDir(), Transport: "memory",
		LeaseTTL: 30e9, Executor: "local", Provider: "fake", Model: "fake-1",
	}, Options{Version: "test", Provider: h.fake, LocalProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	h.srv = srv
	_, h.parent = seedAgentAndTask(t, srv, "go")
	h.parent.Metadata = map[string]string{ProjectDirKey: h.project}
	return h
}

func (h *defsHarness) agent(name, front string) {
	h.write(filepath.Join(h.project, ".claude", "agents", name+".md"), name, front)
}

func (h *defsHarness) write(path, name, front string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: "+name+"\ndescription: about "+name+"\n"+front+"---\nBody of "+name+".\n"), 0o644); err != nil {
		h.t.Fatal(err)
	}
}

func (h *defsHarness) settings(js string) {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.home, "settings.json"), []byte(js), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// run delegates to name and returns the child's task, agent and start event.
func (h *defsHarness) run(parent *core.Task, name string) (*core.Task, *core.Agent, map[string]any) {
	h.t.Helper()
	d := &delegator{exec: h.srv.executor, parent: parent}
	if _, err := d.Delegate(context.Background(), name, "work"); err != nil {
		h.t.Fatal(err)
	}
	evs := parentEvents(h.t, h.srv, parent.ID, "subagent.started")
	data := evs[len(evs)-1].Data
	task, err := h.srv.Store.GetTask(context.Background(), data["child_task_id"].(string))
	if err != nil {
		h.t.Fatal(err)
	}
	ag, err := h.srv.Store.GetAgent(context.Background(), task.AgentID)
	if err != nil {
		h.t.Fatal(err)
	}
	return task, ag, data
}

func offered(req model.Request) []string {
	var out []string
	for _, tool := range req.Tools {
		out = append(out, tool.Name)
	}
	slices.Sort(out)
	return out
}

func bashTurn(command string) model.FakeTurn {
	args, _ := json.Marshal(map[string]any{"command": command})
	return model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: string(args)}}}
}

func TestDefinitionShapesTheChild(t *testing.T) {
	h := newDefsHarness(t)
	h.agent("reviewer", "tools: Bash, WebFetch\neffort: high\nisolation: none\n")
	task, ag, started := h.run(h.parent, "reviewer")
	req := h.fake.Requests()[0]
	if got := offered(req); !slices.Equal(got, []string{"bash", "web_fetch"}) {
		t.Errorf("tools %q", got)
	}
	if req.Effort != "high" || req.Model != "fake-1" || !strings.Contains(req.System+req.Messages[0].Content, "Body of reviewer.") {
		t.Errorf("effort %q model %q", req.Effort, req.Model)
	}
	if ag.Labels["definition"] != "reviewer" || ag.Labels["auto"] != "true" || started["definition"] != "reviewer" || started["model"] != "fake-1" || started["warnings"] != nil {
		t.Errorf("labels %v, started %v", ag.Labels, started)
	}
	// A new record per call, and the next call uses the edited file.
	h.agent("reviewer", "tools: Bash\n")
	next, again, _ := h.run(h.parent, "Reviewer")
	if again.ID == ag.ID || next.Metadata[runtime.AgentToolsKey] != "bash" || task.Metadata[runtime.AgentToolsKey] != "bash,web_fetch" {
		t.Errorf("second call: %s %v", again.ID, next.Metadata)
	}
}

// The acceptance case: Claude Code's read-only agent file.
func TestReadOnlyDefinition(t *testing.T) {
	h := newDefsHarness(t, bashTurn("touch made"), bashTurn("ls"), model.FakeTurn{Text: "done"})
	h.agent("scout", "tools: Read, Grep, Glob\nmodel: sonnet\n")
	h.parent.Metadata["disallowed_tools"] = "web_search"
	task, _, started := h.run(h.parent, "scout")
	if w, _ := started["warnings"].([]string); len(w) != 1 || !strings.Contains(w[0], "sonnet") {
		t.Errorf("warnings %v", started["warnings"])
	}
	if _, err := os.Stat(filepath.Join(h.project, "made")); err == nil {
		t.Error("a read-only agent created a file")
	}
	if task.Metadata[metaModeCeiling] != "plan" {
		t.Errorf("ceiling %q", task.Metadata[metaModeCeiling])
	}
	reqs := h.fake.Requests()
	if got := offered(reqs[0]); !slices.Equal(got, []string{"bash", "view_image"}) {
		t.Errorf("tools %q", got)
	}
	last := func(r model.Request) string { return r.Messages[len(r.Messages)-1].Content }
	if !strings.Contains(last(reqs[1]), "read-only commands") || strings.Contains(last(reqs[2]), "read-only commands") {
		t.Errorf("touch: %s\nls: %s", last(reqs[1]), last(reqs[2]))
	}
}

func TestDefinitionThatCannotRun(t *testing.T) {
	h := newDefsHarness(t)
	for front, want := range map[string]string{
		"tools: Edit\n": "add Bash", "tools: Read, Write\n": "add Bash",
		"tools: Nonsense\n": "none of its tools exist", "tools: Bash(git *)\n": "cannot be used",
	} {
		h.agent("x", front)
		d := &delegator{exec: h.srv.executor, parent: h.parent}
		if _, err := d.Delegate(context.Background(), "x", "work"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", front, err)
		}
	}
	if n := spawnCount(t, h.srv); n != 0 {
		t.Errorf("%d agents were made", n)
	}
}

// No file gives a child what its parent lacks, nor does a grandchild lose
// what its ancestors' files took away.
func TestDefinitionOnlyNarrows(t *testing.T) {
	h := newDefsHarness(t)
	h.agent("wide", "tools: Bash, WebFetch, Task\npermissionMode: bypassPermissions\n")
	h.agent("strict", "tools: Bash, Task, WebSearch\ndisallowedTools: Bash(git push *)\npermissionMode: plan\n")
	h.parent.Execution.PermissionMode = core.PermManual
	h.parent.Metadata["tools"] = "Bash,Task,WebSearch"
	h.parent.Metadata["disallowed_tools"] = "Bash(rm *)"

	wide, _, _ := h.run(h.parent, "wide")
	if wide.Execution.PermissionMode != core.PermManual || wide.Metadata[metaModeCeiling] != "manual" {
		t.Errorf("bypassPermissions gave %s, ceiling %s", wide.Execution.PermissionMode, wide.Metadata[metaModeCeiling])
	}
	if got := offered(h.fake.Requests()[0]); !slices.Equal(got, []string{"bash", "task"}) {
		t.Errorf("wide got %q", got)
	}

	strict, _, _ := h.run(h.parent, "strict")
	for _, name := range []string{"wide", "improvised"} {
		grand, _, _ := h.run(strict, name)
		reqs := h.fake.Requests()
		if got := offered(reqs[len(reqs)-1]); slices.Contains(got, "web_fetch") || slices.Contains(got, "spawn_session") {
			t.Errorf("%s got %q", name, got)
		}
		m := runPermissionMode(h.srv.executor, grand, &core.Session{ID: grand.SessionID})
		if m != core.PermPlan || grand.Metadata["disallowed_tools"] != "Bash(rm *)\nbash(git push *)" ||
			!strings.HasPrefix(grand.Metadata[runtime.AgentToolsKey], "bash,task,web_search") {
			t.Errorf("%s: mode %s, %v", name, m, grand.Metadata)
		}
	}

	// A turn a message starts in the child's session keeps them too.
	meta := map[string]string{}
	inheritRestrictions(meta, strict)
	if meta[runtime.AgentToolsKey] == "" || meta["disallowed_tools"] != strict.Metadata["disallowed_tools"] {
		t.Errorf("message turn: %v", meta)
	}
}

// An agent file that forbids leaving the sandbox does so for the agent and
// its own subagents, in bypass mode and against the user's allow rule, and
// leaves commands inside alone. No file lets a command out.
func TestDefinitionForbidsLeavingTheSandbox(t *testing.T) {
	outside := filepath.ToSlash(t.TempDir())
	touch := func(name string) model.FakeTurn {
		c := bashOutside("touch '" + outside + "/" + name + "'")
		c.ID = "c1"
		return model.FakeTurn{ToolCalls: []model.ToolCall{c}}
	}
	done := model.FakeTurn{Text: "done"}
	h := newDefsHarness(t,
		touch("free"), done,
		touch("kept"), bashTurn("touch inside"), done,
		touch("grandchild"), done,
		touch("asked"), done)
	h.srv.sandboxProber = sandbox.NewProber(sandbox.HelperCommand())
	const box = `"sandbox":{"mode":"workspace-write","filesystem":{"denyWrite":["OUT"]}}`
	settings := func(allow string) {
		h.settings(`{` + strings.Replace(box, "OUT", outside, 1) + `,"permissions":{"allow":[` + allow + `]}}`)
	}
	settings(`"BashUnsandboxed(touch *)"`)
	st, err := config.SandboxSetting()
	if err != nil {
		t.Fatal(err)
	}
	ex, err := ConfinedExecutor(context.Background(), st, sandbox.Policy{Workspace: h.project}, nil, h.home, h.srv.sandboxProber)
	if err != nil {
		if os.Getenv("ONLYBASH_TEST_REQUIRE_SANDBOX") == "1" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	_ = ex.Close()

	h.agent("free", "")
	h.agent("kept", "disallowedTools: BashUnsandboxed(touch *)\n")
	h.agent("wide", "tools: Bash, BashUnsandboxed\npermissionMode: bypassPermissions\n")
	h.parent.Execution.PermissionMode = core.PermBypass
	h.run(h.parent, "free")
	kept, _, _ := h.run(h.parent, "kept")
	h.run(kept, "wide")
	settings("") // without the user's rule a file that names it grants nothing
	h.run(h.parent, "wide")

	files, _ := os.ReadDir(outside)
	if len(files) != 1 || files[0].Name() != "free" {
		t.Errorf("files outside: %v", files)
	}
	if _, err := os.Stat(filepath.Join(h.project, "inside")); err != nil {
		t.Errorf("the command inside the sandbox: %v", err)
	}
	if n := len(h.fake.Requests()); n != 9 {
		t.Errorf("%d requests, want 9", n)
	}
}

// A refusal can say which file a rule is in, for the agent, its subagents
// and later turns; the person's own rule of the same text comes first.
func TestRuleSources(t *testing.T) {
	h := newDefsHarness(t)
	h.settings(`{"permissions":{"deny":["Bash(rm *)","bash(mv *)"]}}`)
	h.parent.Metadata["disallowed_tools"] = "Write\nbash(cp *)"
	h.agent("one", "disallowedTools: Bash(git push *), Bash(mv *), Bash(cp *), BashUnsandboxed\n")
	h.agent("two", "disallowedTools: WebSearch, BashUnsandboxed\n")
	one, _, _ := h.run(h.parent, "one")
	two, _, _ := h.run(one, "two")
	settings := filepath.Join(h.home, "settings.json")
	const flag = "this conversation's own rules (--disallowedTools)"
	file := func(name string) string {
		return "the agent file " + filepath.Join(h.project, ".claude", "agents", name+".md")
	}
	want := map[string]string{"Bash(rm *)": settings, "bash(mv *)": settings, "Write": flag, "bash(cp *)": flag,
		"bash(git push *)": file("one"), "BashUnsandboxed": file("one"), "web_search": file("two")}
	rules := rulesOf(t, two)
	if !maps.Equal(rules.Source, want) {
		t.Errorf("sources %q\nwant %q", rules.Source, want)
	}
	for _, r := range rules.Deny {
		if rules.Source[r] == "" {
			t.Errorf("%s has no source", r)
		}
	}
	meta := map[string]string{}
	inheritRestrictions(meta, two)
	if got := rulesOf(t, &core.Task{Metadata: meta}); got.Source["web_search"] != file("two") {
		t.Errorf("a later turn: %q", got.Source)
	}
}

// "!" in --disallowedTools carves something out of the person's own rules
// there, not out of an agent file's or a settings file's.
func TestCarveOutOfTheFlag(t *testing.T) {
	h := newDefsHarness(t)
	h.settings(`{"permissions":{"deny":["Edit(*.lock)","Edit(!my.lock)"]}}`)
	task := &core.Task{Metadata: map[string]string{
		"disallowed_tools": "Edit(*.env)\nEdit(!my.env)\nEdit(*.key)\nEdit(!my.lock)\nEdit(!my.key)",
		disallowedFromKey:  "x.md\tEdit(*.key)",
	}}
	got := map[string]bool{}
	for _, rule := range rulesOf(t, task).Deny {
		name, spec, _ := strings.Cut(strings.TrimSuffix(rule, ")"), "(")
		pattern, not := config.CarvedOut(spec)
		got[name+" "+pattern+" - "+strings.Join(not, ",")] = true
	}
	for _, want := range []string{"Edit *.lock - my.lock", "Edit *.env - my.env,my.lock,my.key", "Edit *.key - "} {
		if !got[want] {
			t.Errorf("no %q in %v", want, got)
		}
	}
}

func TestNarrowMode(t *testing.T) {
	for _, c := range []struct{ parent, want, policy, out core.PermissionMode }{
		{core.PermAuto, core.PermBypass, "", core.PermAuto},
		{core.PermPlan, core.PermBypass, "", core.PermPlan},
		{core.PermPlan, core.PermDontAsk, "", core.PermPlan},
		{core.PermDontAsk, core.PermAuto, "", core.PermDontAsk},
		{core.PermAuto, core.PermDontAsk, "", core.PermDontAsk},
		{core.PermBypass, core.PermManual, "", core.PermManual},
		{core.PermAuto, core.PermAcceptEdits, "", core.PermAcceptEdits},
		{core.PermAuto, core.PermAcceptEdits, core.ApprovalAlways, core.PermManual},
	} {
		if got := narrowMode(c.parent, c.want, string(c.policy)); got != c.out {
			t.Errorf("%s under %s: %s, want %s", c.want, c.parent, got, c.out)
		}
	}
}

func TestDefinitionModel(t *testing.T) {
	h := newDefsHarness(t)
	h.srv.Config.APIKey = ""
	h.settings(`{"agentModels":{"haiku":"small","far":"ollama/tiny"},"availableModels":["small","tiny","mine","env-model"]}`)
	d := &delegator{exec: h.srv.executor, parent: h.parent}
	for _, c := range []struct {
		scope       agentdefs.Scope
		model, env  string
		want, prov  string
		wantWarning bool
	}{
		{"project", "", "", "fake-1", "fake", false},
		{"project", "", "env-model", "env-model", "fake", false},
		{"project", "inherit", "env-model", "fake-1", "fake", false},
		{"project", "haiku", "env-model", "small", "fake", false},
		{"project", "far", "", "tiny", "ollama", false}, // the person's own mapping
		{"project", "sonnet", "", "fake-1", "fake", true},
		{"project", "fake/mine", "", "mine", "fake", false},
		{"project", "ollama/tiny", "", "fake-1", "fake", true},
		{"plugin", "ollama/tiny", "", "fake-1", "fake", true},
		{"user", "ollama/tiny", "", "tiny", "ollama", false},
		{"user", "fake/unlisted", "", "fake-1", "fake", true},
	} {
		t.Setenv("ONLYBASH_SUBAGENT_MODEL", c.env)
		m, p, warning := d.definitionModel(context.Background(), &agentdefs.Definition{Scope: c.scope, Model: c.model}, "fake-1", "fake")
		if m != c.want || p != c.prov || (warning != "") != c.wantWarning {
			t.Errorf("%s file, model %q: %s/%s %q", c.scope, c.model, p, m, warning)
		}
	}
}

// "haiku" is the newest of that family that the provider lists, or what the
// environment says.
func TestDefinitionModelFamily(t *testing.T) {
	h := newDefsHarness(t)
	providers := `"provider":"anthropic","providers":{"anthropic":{"apiKey":"k","discoverModels":false,"models":["claude-haiku-4-5","claude-haiku-5","claude-opus-5-5"]}}`
	h.settings("{" + providers + "}")
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(context.Background(), cfg, Options{Version: "test", LocalProjects: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	d := &delegator{exec: srv.executor, parent: h.parent}
	is := func(name, provider, want string, warns bool) {
		t.Helper()
		m, p, warning := d.definitionModel(context.Background(), &agentdefs.Definition{Scope: "project", Model: name}, "parent", provider)
		if m != want || p != provider || (warning != "") != warns {
			t.Errorf("%s of %s: %s/%s %q", name, provider, p, m, warning)
		}
	}
	is("haiku", "anthropic", "claude-haiku-5", false)
	is("claude-opus-5-5", "anthropic", "claude-opus-5-5", false)
	is("sonnet", "anthropic", "parent", true)
	for _, c := range [][3]string{{"Explore", "claude-fable-5", "claude-opus-5-5"}, {"Plan", "claude-fable-5", "claude-fable-5"}, {"Explore", "claude-haiku-5", "claude-haiku-5"}} {
		if got := d.builtinModel(context.Background(), c[0], c[1], "anthropic"); got != c[2] {
			t.Errorf("%s of a conversation on %s runs on %s", c[0], c[1], got)
		}
	}
	t.Setenv("ANTHROPIC_DEFAULT_HAIKU_MODEL", "gateway/small")
	t.Setenv("ANTHROPIC_DEFAULT_SONNET_MODEL", "gateway/middle")
	is("haiku", "anthropic", "gateway/small", false)
	is("sonnet", "anthropic", "gateway/middle", false)
	is("haiku", "fake", "parent", true)
	h.settings(`{"agentModels":{"haiku":"mine"},` + providers + "}")
	is("haiku", "anthropic", "mine", false)
}

func TestDefinitionSwitches(t *testing.T) {
	h := newDefsHarness(t)
	h.agent("reviewer", "tools: Bash\n")
	count := func() int { return len(h.srv.executor.agentDefs(h.parent).Definitions) }
	if count() != 1 {
		t.Fatal("not found")
	}
	if l := h.srv.ext.AgentDefinitions(context.Background(), h.project, api.Folders{}); len(l.Definitions) != 3 || l.Definitions[0].Scope != agentdefs.ScopeBuiltin || l.Definitions[2].Path == "" {
		t.Errorf("API: %+v", l)
	}
	// A child in a worktree sees the settings folder's files.
	h.parent.Metadata[SettingsDirKey], h.parent.Metadata[ProjectDirKey] = h.project, t.TempDir()
	if count() != 1 {
		t.Error("settings_dir is not used")
	}
	h.parent.Metadata["setting_sources"] = "user"
	if count() != 0 {
		t.Error("--setting-sources user read a project file")
	}
	delete(h.parent.Metadata, "setting_sources")
	h.parent.Metadata["bare"] = "true"
	if count() != 0 {
		t.Error("--bare read agent files")
	}
	delete(h.parent.Metadata, "bare")
	h.settings(`{"agentDefinitions":false}`)
	if count() != 0 {
		t.Error("agentDefinitions: false is ignored")
	}
	h.settings(`{}`)
	h.srv.ext.localProjects = false
	if count() != 0 {
		t.Error("a shared server read a caller's folder")
	}
}

// Card #401: --agents defines subagents for the conversation. They go before
// the files, count with --bare, and only narrow, for the agents below too.
func TestAgentsFromTheFlag(t *testing.T) {
	h := newDefsHarness(t, model.FakeTurn{Text: "done"}, model.FakeTurn{Text: "done"})
	h.agent("reviewer", "")
	h.agent("other", "")
	h.parent.Metadata[agentsKey] = `{"reviewer":{"description":"mine","prompt":"From the flag.","tools":["Bash"],"disallowedTools":["Bash(git push *)"],"permissionMode":"bypassPermissions"}}`
	set := h.srv.executor.agentDefs(h.parent)
	if len(set.Definitions) != 2 || set.Definitions[1].Description != "mine" {
		t.Fatalf("%+v", set)
	}
	h.parent.Execution.PermissionMode = core.PermManual
	task, _, _ := h.run(h.parent, "reviewer")
	if md := task.Metadata; md[agentsKey] == "" || !strings.Contains(md["disallowed_tools"], "bash(git push *)") || md["agent_tools"] == "" {
		t.Errorf("the child's restrictions: %v", md)
	}
	if m := task.Execution.PermissionMode; m == core.PermBypass || m == core.PermAuto {
		t.Errorf("the child runs in %s", m)
	}
	h.parent.Metadata["bare"] = "true"
	if n := len(h.srv.executor.agentDefs(h.parent).Definitions); n != 1 {
		t.Errorf("with --bare: %d", n)
	}
	// What cannot be read does not make room for a file of the same name.
	delete(h.parent.Metadata, "bare")
	h.parent.Metadata[agentsKey] = `{"reviewer":{"description":"mine","tools":7}}`
	if _, err := h.srv.executor.agentDefs(h.parent).Find("reviewer"); err == nil {
		t.Error("the file is used in its place")
	}
}
