package server

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
)

// Setup hooks run before SessionStart, only when asked, and decide nothing;
// --init-only asks no model.
func TestSetupHooks(t *testing.T) {
	h := newHookHarness(t, texts(3))
	h.logging("echo said; echo loud >&2; exit 2", hooks.Setup, hooks.SessionStart)
	describe := map[string]string{core.MetaDescribe: "true"}
	first := h.turn("", "one", describe)
	if got := h.logged(); got != "SessionStart startup" {
		t.Fatalf("without --init: %q", got)
	}
	describe[setupKey] = "maintenance"
	second := h.turn(first.SessionID, "two", describe)
	if got := h.logged(); got != "SessionStart startup\nSetup maintenance" || second.State != core.TaskCompleted {
		t.Fatalf("%s %q", second.State, got)
	}
	if p := h.lastPrompt(); strings.Contains(p, "said") {
		t.Errorf("the model reads what a Setup hook printed: %s", p)
	}
	ends := parentEvents(t, h.srv, second.ID, "hook.finished")
	if len(ends) != 1 {
		t.Fatalf("%d ends", len(ends))
	}
	start, end := parentEvents(t, h.srv, second.ID, "hook.started")[0].Data, ends[0].Data
	if start["hook_id"] == "" || start["hook_id"] != end["hook_id"] || end["hook_name"] != "Setup:maintenance" || end["stdout"] != "said\n" || end["stderr"] != "loud\n" || end["message"] != nil {
		t.Errorf("%v\n%v", start, end)
	}

	asked := len(h.fake.Requests())
	only := h.turn("", "Setup", map[string]string{setupKey: "init", setupOnlyKey: "true"})
	if only.State != core.TaskCompleted || len(h.fake.Requests()) != asked {
		t.Errorf("--init-only: %s %s, %d requests", only.State, only.Error, len(h.fake.Requests())-asked)
	}
	if got := h.logged(); !strings.HasSuffix(got, "\nSetup init\nSessionStart startup") {
		t.Errorf("--init-only: %q", got)
	}
	if ev := parentEvents(t, h.srv, only.ID, "hook.finished"); len(ev) != 2 || ev[0].Data["hook_id"] != nil {
		t.Errorf("output that nobody asked for is kept: %+v", ev)
	}
}

// --include-hook-events: the other events' output, too.
func TestHookEventsForTheClient(t *testing.T) {
	h := newHookHarness(t, append(bashTurns("true"), bashTurns("true")...))
	h.logging("echo said", hooks.PostToolUse)
	for _, all := range []string{"", "true"} {
		task := h.run(h.project, map[string]string{core.MetaDescribe: "true", hookEventsKey: all})
		d := parentEvents(t, h.srv, task.ID, "hook.finished")[0].Data
		if (d["hook_id"] != nil) != (all == "true") || all == "true" && (d["stdout"] != "said\n" || d["hook_name"] != "PostToolUse:Bash") {
			t.Errorf("hook_events %q: %v", all, d)
		}
	}
}

// --safe-mode leaves out what the person has added, and keeps permission
// rules, the web tools and the managed hooks.
func TestSafeMode(t *testing.T) {
	h := newHookHarness(t, append(texts(2), bashTurns("touch denied")...))
	h.write(filepath.Join(h.project, "AGENTS.md"), "Say BLUE.")
	h.write(filepath.Join(h.project, ".claude", "agents", "reviewer.md"), "---\nname: reviewer\ndescription: d\n---\nBody\n")
	h.write(filepath.Join(h.project, ".claude", "skills", "greet", "SKILL.md"), "---\nname: greet\ndescription: Greets GREEN\n---\nBody\n")
	h.settings(h.shared(), "touch "+h.mark, `,"permissions":{"deny":["Bash(touch denied)"]}`)
	h.approve()
	h.run(h.project, nil)
	plain := h.fake.Requests()[0]
	whole := func(req model.Request) string { return fmt.Sprint(req.System, req.Tools) }
	if got := whole(plain); !fileExists(h.mark) || !strings.Contains(got, "BLUE") || !strings.Contains(got, "GREEN") {
		t.Fatalf("the test sets nothing up: hook %v\n%s", fileExists(h.mark), got)
	}
	managed := filepath.Join(t.TempDir(), "managed-ran")
	h.settings(config.ManagedSettingsPath(), "touch "+managed, `,"enableHooks":true`)
	h.write(h.mark, "")

	safe := map[string]string{safeModeKey: "true", agentsKey: `{"flag":{"description":"d","prompt":"p"}}`}
	task := h.run(h.project, safe)
	req := h.fake.Requests()[1]
	if got := whole(req); strings.Contains(got, "BLUE") || strings.Contains(got, "GREEN") || !strings.Contains(strings.Join(offered(req), " "), "web_fetch") {
		t.Errorf("tools %v, system:\n%s", offered(req), req.System)
	}
	if n := len(h.srv.executor.agentDefs(task).Definitions); n != 0 {
		t.Errorf("%d agents", n)
	}
	for _, ev := range parentEvents(t, h.srv, task.ID, "hook.started") {
		if ev.Data["source"] == ".onlybash/settings.json" {
			t.Errorf("a project hook ran: %v", ev.Data)
		}
	}
	if !fileExists(managed) {
		t.Error("the managed hooks did not run")
	}
	h.run(h.project, safe)
	if fileExists(filepath.Join(h.project, "denied")) {
		t.Error("the deny rule does not count")
	}
}

// --permission-prompts none: what would ask is refused and nothing waits.
func TestPermissionPromptsNone(t *testing.T) {
	h := newHookHarness(t, bashTurns("touch asked"))
	h.settings(h.shared(), "true", `,"permissions":{"ask":["Bash(touch *)"]}`)
	task := h.run(h.project, map[string]string{promptsKey: "none", InteractiveKey: "true"})
	if ev := parentEvents(t, h.srv, task.ID, "tool.end"); task.State != core.TaskCompleted || len(ev) != 1 || ev[0].Data["refused"] == nil {
		t.Fatalf("%s %+v", task.State, ev)
	}
	for _, tool := range offered(h.fake.Requests()[0]) {
		if tool == "ask_user_question" {
			t.Error("it can still ask questions")
		}
	}
}

// --append-subagent-system-prompt reaches subagents at every depth, but not
// the conversation, nor a copy of it.
func TestAppendSubagentPrompt(t *testing.T) {
	h := newDefsHarness(t, texts(3)...)
	h.parent.Metadata["append_subagent_system_prompt"] = "Cite PATHS."
	child, _, _ := h.run(h.parent, "helper")
	h.run(child, "helper")
	h.parent.SessionID = child.SessionID // a conversation to copy
	d := &delegator{exec: h.srv.executor, parent: h.parent, fork: true}
	if _, err := d.Delegate(context.Background(), forkName, "work"); err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, true, false} {
		if got := strings.HasSuffix(strings.TrimSpace(h.fake.Requests()[i].System), "Cite PATHS."); got != want {
			t.Errorf("request %d has it: %v", i, got)
		}
	}
}

// --exclude-dynamic-system-prompt-sections counts for subagents at every depth.
func TestMovedSectionsOfSubagents(t *testing.T) {
	h := newDefsHarness(t, texts(2)...)
	h.parent.Metadata["exclude_dynamic_system_prompt_sections"] = "true"
	child, _, _ := h.run(h.parent, "helper")
	h.run(child, "helper")
	for i, r := range h.fake.Requests() {
		if strings.Contains(r.System, "Workspace root: ") || !strings.Contains(r.Messages[0].Content, "Workspace root: ") {
			t.Errorf("request %d: %s", i, r.Messages[0].Content)
		}
	}
}
