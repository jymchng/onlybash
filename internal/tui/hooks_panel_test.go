package tui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/startedby"
)

// hookList is a project with n hooks, as the daemon reports it.
func hookList(t *testing.T, n int) (func() *client.HookList, func() hooks.Status) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "none.json"))
	dir := t.TempDir()
	var cmds []string
	for i := range n {
		cmds = append(cmds, fmt.Sprintf(`{"type":"command","command":"echo hook-%d"}`, i+1))
	}
	path := filepath.Join(dir, ".onlybash", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[`+strings.Join(cmds, ",")+`]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	load := func() *client.HookList {
		set := hooks.Load(dir, nil)
		return &client.HookList{Set: *set, Pending: set.PendingCount()}
	}
	return load, func() hooks.Status { return load().Sources[0].Status }
}

func TestHooksPanel(t *testing.T) {
	load, status := hookList(t, 2)
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.applyHooks(hooksLoadedMsg{startup: true, list: load()})
	if v := m.View(); !strings.Contains(v, "2 project hooks need approval · /hooks") || m.hooksPanel != nil {
		t.Fatalf("start-up line:\n%s", v)
	}
	m.openHooksSheet()
	m.applyHooks(hooksLoadedMsg{list: load()})
	if v := m.View(); !strings.Contains(v, ".onlybash/settings.json   2 hooks · needs approval") {
		t.Fatalf("list:\n%s", v)
	}
	m = pressKeys(t, m, kEnter)
	for _, w := range []string{"PreToolUse on Bash", "runs: echo hook-1", "runs: echo hook-2", "sha256:", "❯ Back"} {
		if v := m.View(); !strings.Contains(v, w) {
			t.Fatalf("page missing %q:\n%s", w, v)
		}
	}
	m = pressKeys(t, m, kEnter) // Back
	if status() != hooks.StatusUnapproved {
		t.Fatal("a stray Enter decided")
	}
	m = pressKeys(t, m, kEnter, kUp, kEnter)
	if status() != hooks.StatusDenied {
		t.Fatalf("after Deny: %s", status())
	}
	m.applyHooks(hooksLoadedMsg{list: load()})
	ask := startedby.Daemon
	startedby.Daemon = func() bool { return true } // this screen is one that the agent opened
	m = pressKeys(t, m, kEnter, kUp, kUp, kEnter)
	startedby.Daemon = ask
	if v := m.View(); status() != hooks.StatusDenied || !strings.Contains(v, "only you can do this") {
		t.Fatalf("a program of the agent: %s\n%s", status(), v)
	}
	m = pressKeys(t, m, kEnter)
	if status() != hooks.StatusApproved {
		t.Fatalf("after Approve: %s", status())
	}
	m = pressKeys(t, m, kEsc)
	if m.hooksPanel != nil {
		t.Fatal("still open")
	}
}

// Approve does nothing until every line was on screen.
func TestHooksPanelShowsEverythingFirst(t *testing.T) {
	load, status := hookList(t, 30)
	m := newModel(plainOpts())
	m.width, m.height = 80, 30
	m.openHooksSheet()
	m.applyHooks(hooksLoadedMsg{list: load()})
	m = pressKeys(t, m, kEnter, kUp, kUp, kEnter)
	if status() != hooks.StatusUnapproved || !strings.Contains(m.View(), "Read to the end first") {
		t.Fatalf("approved unseen: %s\n%s", status(), m.View())
	}
	seen := m.View()
	for range 20 {
		if status() == hooks.StatusApproved {
			break
		}
		m = pressKeys(t, m, kEnter)
		seen += m.View()
	}
	if status() != hooks.StatusApproved || !strings.Contains(seen, "echo hook-30") {
		t.Fatalf("not approved after reading: %s", status())
	}
}

func TestHooksPanelRemote(t *testing.T) {
	load, _ := hookList(t, 1)
	o := plainOpts()
	o.RemoteServer = true
	m := newModel(o)
	m.width, m.height = 100, 40
	m.openHooksSheet()
	m.applyHooks(hooksLoadedMsg{list: load()})
	m = pressKeys(t, m, kEnter)
	if v := m.View(); strings.Contains(v, "Approve") || !strings.Contains(v, "decide there") {
		t.Fatalf("remote page:\n%s", v)
	}
}

func TestHooksStartupErrorsStayQuiet(t *testing.T) {
	m := newModel(plainOpts())
	n := len(m.history)
	m.applyHooks(hooksLoadedMsg{startup: true, err: errors.New("404")}) // an older daemon
	m.applyHooks(hooksLoadedMsg{startup: true, list: &client.HookList{}})
	if len(m.history) != n || m.hooksPanel != nil {
		t.Fatal("the start-up check said something")
	}
}

func TestHookEventsInTheConversation(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.posted = []postedMsg{{id: "m1", text: "my password"}}
	m.applyUserMessage(&core.Event{Type: "user.message", Data: map[string]any{"ids": []any{"m1"}, "texts": []any{"my password"}, "blocked": true, "reason": "secret found"}})
	m.applyHookEvent(&core.Event{Type: "hook.finished", Data: map[string]any{"event": "Stop", "outcome": "ok", "message": "all good"}})
	m.applyHookEvent(&core.Event{Type: "hook.finished", Data: map[string]any{"event": "Stop", "outcome": "ok"}})
	m.applyHookEvent(&core.Event{Type: "skill.command", Data: map[string]any{"skill": "pr", "command": "make", "exit_code": 0.0}})
	m.applyHookEvent(&core.Event{Type: "skill.command", Data: map[string]any{"skill": "pr", "command": "rm x", "not_run": "no rm"}})
	m.applyHookEvent(&core.Event{Type: "skill.command", Data: map[string]any{"skill": "pr", "command": "ls", "hook_failed": "it broke"}})
	v := m.View()
	if !strings.Contains(v, "a hook blocked this message: secret found") || strings.Count(v, "Stop hook") != 1 || !strings.Contains(v, "all good") ||
		!strings.Contains(v, "Not run in /pr: rm x (blocked by hook: no rm)") || !strings.Contains(v, "Ran anyway in /pr: ls (it broke)") || strings.Contains(v, "make") || len(m.posted) != 0 {
		t.Fatalf("history:\n%s", v)
	}
}

// -p: one line on stderr with the count and the command.
func TestPrintModeNamesWithheldHooks(t *testing.T) {
	var errOut bytes.Buffer
	o := plainOpts()
	o.Err = &errOut
	var w withheldNote
	for _, ev := range []core.Event{
		{Type: "task.started"},
		{Type: "hooks.withheld", Data: map[string]any{"count": float64(2), "file": ".onlybash/settings.json"}},
		{Type: "hooks.withheld", Data: map[string]any{"count": float64(1), "file": "~/.onlybash/settings.json"}},
		{Type: "turn.start"}, {Type: "task.completed"},
	} {
		w.see(&o, &ev)
	}
	if got := errOut.String(); strings.Count(got, "\n") != 1 || !strings.Contains(got, "3 hooks were not run") || !strings.Contains(got, "onlybash hooks approve") {
		t.Fatalf("stderr %q", got)
	}
}

// Switches that are off because of a broken file: said at once with -p, and
// in the conversation.
func TestSwitchesOffAreShown(t *testing.T) {
	ev := core.Event{Type: "settings.switches_off", Data: map[string]any{"message": "webTools counts as off: settings /x/settings.json"}}
	var errOut bytes.Buffer
	o := plainOpts()
	o.Err = &errOut
	var w withheldNote
	w.see(&o, &ev)
	if got := errOut.String(); got != "onlybash: webTools counts as off: settings /x/settings.json\n" {
		t.Errorf("stderr %q", got)
	}
	m := newModel(o)
	m.applySwitchesOff(&ev)
	if got := strings.Join(m.history, ""); !strings.Contains(got, "webTools counts as off") {
		t.Errorf("history %q", got)
	}
}

// That commands run without the sandbox is said once: at the start, or by the
// daemon where the start did not look, as with another computer's.
func TestNoSandboxIsSaidOnce(t *testing.T) {
	ev := core.Event{Type: "settings.switches_off", Data: map[string]any{"message": sandbox.Unconfined + "no user namespaces."}}
	for _, said := range []bool{false, true} {
		var errOut bytes.Buffer
		o := plainOpts()
		o.Err, o.SaidUnconfined = &errOut, said
		(&withheldNote{}).see(&o, &ev)
		m := newModel(o)
		m.applySwitchesOff(&ev)
		if inPrint, inChat := errOut.Len() > 0, strings.Contains(strings.Join(m.history, ""), "no user namespaces"); inPrint == said || inChat == said {
			t.Errorf("said at the start: %v; with -p %q, in the conversation %q", said, errOut.String(), m.history)
		}
	}
}

func TestRequireHooksReachesTheTask(t *testing.T) {
	o := plainOpts()
	if _, ok := taskMetadata(&o)["require_hooks"]; ok {
		t.Fatal("set without the flag")
	}
	if o.RequireHooks = true; taskMetadata(&o)["require_hooks"] != "true" {
		t.Fatal("not sent")
	}
}

// A plugin's hooks are shown whole and decided with the plugin.
func TestHooksPanelShowsPluginHooks(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.openHooksSheet()
	list := &client.HookList{Set: hooks.Set{Sources: []hooks.Source{{Scope: hooks.ScopePlugin, Plugin: "guard@team", Path: "/p/hooks/hooks.json",
		Status: hooks.StatusApproved, Hash: "sha256:abc", Handlers: []hooks.Handler{{Event: "Stop", Type: "command", Command: "check-me"}}}}}}
	m.applyHooks(hooksLoadedMsg{list: list})
	if v := m.View(); !strings.Contains(v, "plugin guard@team   1 hook · approved") {
		t.Fatalf("list:\n%s", v)
	}
	m = pressKeys(t, m, kEnter)
	if v := m.View(); !strings.Contains(v, "runs: check-me") || !strings.Contains(v, "Part of the plugin guard@team") || strings.Contains(v, "Deny") {
		t.Fatalf("page:\n%s", v)
	}
}

// Card #404: print mode says that an http hook got no answer, whatever the
// event, and no other tool hook's message.
func TestPrintSaysAnHTTPHookFailed(t *testing.T) {
	var out bytes.Buffer
	o, w := &Options{Err: &out}, &withheldNote{}
	for msg, failed := range map[string]any{"http://127.0.0.1:1/ got no usable answer": true, "all good": nil} {
		w.see(o, &core.Event{Type: "hook.finished", Data: map[string]any{"event": "PreToolUse", "message": msg, "failed": failed}})
	}
	if got := out.String(); !strings.Contains(got, "got no usable answer") || strings.Contains(got, "all good") {
		t.Errorf("%q", got)
	}
}
