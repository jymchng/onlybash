package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// lastTools are the names of the tools of the newest request.
func (h *hookHarness) lastTools() (names []string) {
	reqs := h.fake.Requests()
	for _, t := range reqs[len(reqs)-1].Tools {
		names = append(names, t.Name)
	}
	return names
}

func TestRestrictedSession(t *testing.T) {
	h := newHookHarness(t, texts(6))
	h.write(filepath.Join(h.project, "AGENTS.md"), "OWN INSTRUCTIONS")
	h.write(filepath.Join(h.project, ".claude", "skills", "mine", "SKILL.md"), "---\ndescription: d\n---\nx")
	trustRepository(t, h.project)
	h.settings(config.SettingsPath(), "touch "+h.mark, `,"permissions":{"defaultMode":"bypassPermissions"}`)
	for _, src := range hooks.Load(h.project, nil).Sources {
		if err := hooks.Decide(src, hooks.Approved); err != nil {
			t.Fatal(err)
		}
	}
	flags := map[string]string{runtime.RestrictedKey: "true"}
	first := h.turn("", "one", flags)
	if first.State != core.TaskCompleted {
		t.Fatalf("%s %s", first.State, first.Error)
	}
	check := func(when string) {
		t.Helper()
		got := h.lastTools()
		for _, name := range []string{"bash", "web_fetch", "web_search", "skill", "send_message", "spawn_session", "reminder", "workflow", "auto_memory", "enter_worktree", "shell_output"} {
			if slices.Contains(got, name) {
				t.Errorf("%s: the tool %s is offered", when, name)
			}
		}
		for _, name := range []string{"read", "write", "edit"} {
			if !slices.Contains(got, name) {
				t.Errorf("%s: no tool %s in %v", when, name, got)
			}
		}
		if p := h.lastPrompt(); strings.Contains(p, "OWN INSTRUCTIONS") {
			t.Errorf("%s: the project's instruction file is read", when)
		}
	}
	check("the first turn")
	if wasMade(h.mark) {
		t.Error("a hook of the person's settings ran")
	}
	// Another client goes on without the flag, and asks for more.
	h.turn(first.SessionID, "two", map[string]string{"setting_sources": "user"})
	check("a later turn without the flag")
	ctx := context.Background()
	sess, err := h.srv.Store.GetSession(ctx, first.SessionID)
	if err != nil || !sess.Restricted {
		t.Fatalf("%+v %v", sess, err)
	}
	if m := permissionModeWith(h.srv.executor, &core.Task{Execution: core.ExecutionConfig{PermissionMode: core.PermBypass}}, sess, &config.PermissionSettings{}); m == core.PermBypass {
		t.Error("bypassPermissions counts")
	}
	if err := h.srv.executor.noMessages(ctx, first.SessionID); err == nil {
		t.Error("it takes messages")
	}
	// Its subagents have the flag from their conversation.
	child := map[string]string{}
	inheritRestrictions(child, &core.Task{Metadata: flags})
	if child[runtime.RestrictedKey] != "true" {
		t.Errorf("%v", child)
	}
	// The administrator's hooks and those of --settings are not the person's.
	h.settings(config.ManagedSettingsPath(), "touch "+h.mark, `,"enableHooks":true`)
	h.turn(first.SessionID, "three", nil)
	if !wasMade(h.mark) {
		t.Error("the administrator's hook did not run")
	}
}

func TestRestrictedCopy(t *testing.T) {
	h := newHookHarness(t, texts(3))
	first := h.turn("", "one", map[string]string{runtime.RestrictedKey: "true"})
	second := h.turn("", "two", nil)
	if !slices.Contains(h.lastTools(), "bash") {
		t.Fatal("another conversation is restricted, too")
	}
	h.srv.executor.changeSession(context.Background(), second.SessionID, func(s *core.Session) { s.CopyOf = first.SessionID })
	h.turn(second.SessionID, "three", nil)
	if slices.Contains(h.lastTools(), "bash") {
		t.Error("a copy of a restricted conversation has bash")
	}
}

func TestRestrictedBash(t *testing.T) {
	h := newHookHarness(t, []model.FakeTurn{{Text: "ok"}, {Text: "ok"}})
	task := h.turn("", "one", map[string]string{runtime.RestrictedKey: "true", "tools": "Bash"})
	switch {
	case task.State == core.TaskCompleted:
		if !slices.Contains(h.lastTools(), "bash") {
			t.Error("bash was named and is not offered")
		}
	case !strings.Contains(task.Error, "command sandbox"):
		t.Errorf("%s %s", task.State, task.Error)
	}
	flag := &config.Settings{}
	st, network, err := config.RestrictedSandbox(flag)
	if err != nil || !st.On() || st.UnsandboxedAllowed() || st.MayBeMissing() || network {
		t.Errorf("%+v %v %v", st, network, err)
	}
	h.srv.Config.Executor = "none"
	if task := h.turn("", "two", map[string]string{runtime.RestrictedKey: "true", "tools": "Bash"}); task.State != core.TaskFailed {
		t.Errorf("bash without a sandbox: %s", task.State)
	}
}

// Neither the agent nor sandbox.excludedCommands takes a command of a
// restricted run out of the sandbox.
func TestRestrictedStaysInTheSandbox(t *testing.T) {
	for _, on := range []bool{false, true} {
		cfg := runtime.Config{Sandbox: &runtime.SandboxInfo{AllowUnsandboxed: true, Excluded: []string{"docker *"}}}
		task := &core.Task{Metadata: map[string]string{"tools": "Bash"}}
		if on {
			task.Metadata[runtime.RestrictedKey] = "true"
		}
		applyRestricted(&cfg, task)
		if got := cfg.Sandbox.AllowUnsandboxed || len(cfg.Sandbox.Excluded) > 0; got == on {
			t.Errorf("restricted %v: %+v", on, cfg.Sandbox)
		}
	}
}

func wasMade(path string) bool { _, err := os.Stat(path); return err == nil }
