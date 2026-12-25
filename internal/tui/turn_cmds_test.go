package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEffortAddDirCopyCommands(t *testing.T) {
	m := newModel(plainOpts())
	m.effortCommand("high")
	if m.opts.Effort != "high" || taskMetadata(&m.opts)["effort"] != "high" {
		t.Fatalf("effort %q", m.opts.Effort)
	}
	m.effortCommand("huge")
	if m.opts.Effort != "high" || !strings.Contains(stripANSI(strings.Join(m.history, "")), `Unknown effort level "huge"`) {
		t.Fatal("bad level changed effort or said nothing")
	}
	dir := t.TempDir()
	m.addDirCommand(dir)
	m.addDirCommand(dir)
	if len(m.opts.AddDirs) != 1 || !strings.Contains(taskMetadata(&m.opts)["add_dirs"], dir) {
		t.Fatalf("add dirs %v", m.opts.AddDirs)
	}
	var copied []string
	orig := osc52
	t.Cleanup(func() { osc52 = orig })
	osc52 = func(s string) { copied = append(copied, s) }
	m.copyCommand("")
	if len(copied) != 0 || !strings.Contains(stripANSI(strings.Join(m.history, "")), "No response to copy yet.") {
		t.Fatal("copied with no answers")
	}
	m.answers = []string{"first", "second"}
	m.copyCommand("2")
	if len(copied) != 1 || copied[0] != "first" {
		t.Fatalf("copied %v", copied)
	}
}

func TestContextCommand(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 100
	m.contextCommand()
	if !strings.Contains(stripANSI(strings.Join(m.history, "")), "nothing yet") {
		t.Fatal("empty context")
	}
	m.ctxUsed, m.ctxLimit = 50_000, 200_000
	m.contextCommand()
	out := stripANSI(strings.Join(m.history, ""))
	if strings.Count(out, "⛁") != 50+1 || !strings.Contains(out, "50.0k/200k tokens (25%)") && !strings.Contains(out, "50k/200k tokens (25%)") {
		t.Fatalf("grid:\n%s", out)
	}
	m.status.last, m.ctxLimit = map[string]float64{"context_window": 200_000}, 160_000
	m.contextCommand()
	if out := stripANSI(strings.Join(m.history, "")); !strings.Contains(out, "The model takes 200k; summarized at 160k") {
		t.Fatalf("no window:\n%s", out)
	}
}

func TestPermissionsCommand(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"permissions":{"allow":["Bash(git *)"],"ask":["Write"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	o := plainOpts()
	o.DisallowedTools = []string{"WebSearch"}
	m := newModel(o)
	m.width = 120
	m.permissionsCommand("list")
	out := stripANSI(strings.Join(m.history, ""))
	for _, want := range []string{"Allow (runs without asking): Bash(git *)", "Ask (always asks): Write", "Deny (refused): WebSearch",
		"Mode: auto mode on (shift+tab to cycle: auto mode → manual mode → accept edits → plan mode)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in:\n%s", want, out)
		}
	}
}

func TestSideAnswerReplacesPending(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 100
	m.sessionReply("/btw two plus two", "asking aside…", false)
	at := len(m.history) - 2
	m.history = append(m.history, "later line\n")
	next, _ := m.Update(sideAnswerMsg{at: at, command: "/btw two plus two", text: "4"})
	out := stripANSI(strings.Join(next.(model).history, ""))
	if strings.Contains(out, "asking aside") || strings.Index(out, "⎿  4") > strings.Index(out, "later line") {
		t.Fatalf("answer not in place:\n%s", out)
	}
}

func TestDiffCommand(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	m := newModel(plainOpts())
	m.width = 100
	m.diffCommand()
	if !strings.Contains(stripANSI(strings.Join(m.history, "")), "Not a git repository") {
		t.Fatal("outside git")
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	os.WriteFile("a.txt", []byte("one\n"), 0o644)
	run("add", "a.txt")
	run("commit", "-qm", "init")
	os.WriteFile("a.txt", []byte("two\n"), 0o644)
	os.WriteFile("new.txt", []byte("x\n"), 0o644)
	m.diffCommand()
	out := stripANSI(strings.Join(m.history, ""))
	for _, want := range []string{"a.txt | 2", "Untracked: new.txt", "+two"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestResumedSwitchesConversation(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 100
	m.sessionID, m.answers = "ses_old", []string{"old answer"}
	m.history = append(m.history, "old turn\n")
	next, _ := m.Update(resumedMsg{command: "/resume 1", id: "ses_b", title: "Fix the parser", entries: []map[string]any{{"role": "user", "content": "parse this"}}})
	m = next.(model)
	out := stripANSI(strings.Join(m.history, ""))
	if m.sessionID != "ses_b" || len(m.answers) != 0 || strings.Contains(out, "old turn") || !strings.Contains(out, `Resumed "Fix the parser"`) {
		t.Fatalf("session %s, history:\n%s", m.sessionID, out)
	}
}

func TestRewoundRestoresPrompt(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 100
	m.sessionID = "ses_a"
	if got := rewindListText([]string{"first", "second"}); !strings.Contains(got, " 2. second") {
		t.Fatalf("list %q", got)
	}
	next, _ := m.Update(rewoundMsg{command: "/rewind 2", entries: []map[string]any{{"role": "user", "content": "first"}}, prompt: "second"})
	m = next.(model)
	if m.input.Value() != "second" || m.sessionID != "ses_a" || !strings.Contains(stripANSI(strings.Join(m.history, "")), "first") {
		t.Fatalf("input %q session %q", m.input.Value(), m.sessionID)
	}
	next, _ = m.Update(rewoundMsg{command: "/rewind 1", prompt: "first", fresh: true})
	if m = next.(model); m.sessionID != "" {
		t.Fatal("rewinding past the first prompt keeps the session")
	}
}

func TestThemeCommand(t *testing.T) {
	var saved string
	orig := saveTheme
	t.Cleanup(func() { saveTheme = orig })
	saveTheme = func(name string) error { saved = name; return nil }
	t.Cleanup(func() { SetTheme("dark") })
	m := newModel(plainOpts())
	m.width = 100
	m.themeCommand("light-ansi")
	if themeName() != "light-ansi" || saved != "light-ansi" {
		t.Fatalf("theme %s saved %s", themeName(), saved)
	}
	m.themeCommand("")
	if !strings.Contains(stripANSI(strings.Join(m.history, "")), "✔ light-ansi") {
		t.Fatal("current theme not marked")
	}
	m.themeCommand("neon")
	if themeName() != "light-ansi" {
		t.Fatal("unknown theme applied")
	}
	if p := themedStyles(); p.red.lipgloss().GetForeground() != lipgloss.Color("1") {
		t.Fatalf("ansi red %v", p.red.lipgloss().GetForeground())
	}
}

func TestContextCommandCategories(t *testing.T) {
	m := newModel(plainOpts())
	m.width = 120
	m.ctxUsed, m.ctxLimit = 20_000, 200_000
	m.ctxParts = map[string]int{"system_prompt": 2000, "tools": 6000, "messages": 2000}
	m.contextCommand()
	out := stripANSI(strings.Join(m.history, ""))
	for _, want := range []string{"System prompt: 4.0k (2.0%)", "System tools: 12.0k (6.0%)", "Messages: 4.0k (2.0%)", "Free space: 180.0k (90.0%)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "MCP tools") {
		t.Fatal("empty category listed")
	}
}

func TestPermissionsEdit(t *testing.T) {
	home, proj := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	t.Chdir(proj)
	m := newModel(plainOpts())
	m.width = 120
	m.permissionsCommand("allow Bash(git status)")
	m.permissionsCommand("deny WebFetch --user")
	local, _ := os.ReadFile(filepath.Join(proj, ".onlybash", "settings.local.json"))
	user, _ := os.ReadFile(filepath.Join(home, "settings.json"))
	if !strings.Contains(string(local), `"Bash(git status)"`) || !strings.Contains(string(user), `"WebFetch"`) {
		t.Fatalf("local %s user %s", local, user)
	}
	m.permissionsCommand("remove Bash(git status)")
	local, _ = os.ReadFile(filepath.Join(proj, ".onlybash", "settings.local.json"))
	if strings.Contains(string(local), "git status") {
		t.Fatalf("not removed: %s", local)
	}
	m.permissionsCommand("grant X")
	if !strings.Contains(stripANSI(strings.Join(m.history, "")), "Usage: /permissions") {
		t.Fatal("bad verb accepted")
	}
}

func TestStatusLine(t *testing.T) {
	var saved []string
	orig := saveStatusLine
	t.Cleanup(func() { saveStatusLine = orig })
	saveStatusLine = func(c string) error { saved = append(saved, c); return nil }
	o := plainOpts()
	o.Model = "m-1"
	m := newModel(o)
	m.width = 100
	cmd := m.statusLineCommand(`python3 -c "import json,sys; print('model=' + json.load(sys.stdin)['model']['id']); print('second')"`)
	if cmd == nil || len(saved) != 1 {
		t.Fatal("not set")
	}
	next, _ := m.Update(cmd())
	m = next.(model)
	if m.statusText != "model=m-1\nsecond" || !strings.Contains(m.View(), "model=m-1\n  second") {
		t.Fatalf("status %q", m.statusText)
	}
	m.statusLineCommand("off")
	if m.statusText != "" || saved[1] != "" || strings.Contains(m.View(), "model=m-1") {
		t.Fatal("not removed")
	}
}

func TestStatusLineSetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	if err := saveStatusLine("echo hi"); err != nil {
		t.Fatal(err)
	}
	st, err := config.LoadSettings()
	if err != nil || st.StatusLine == nil || st.StatusLine.Command != "echo hi" || st.StatusLine.Type != "command" {
		t.Fatalf("%+v %v", st.StatusLine, err)
	}
	if err := saveStatusLine(""); err != nil {
		t.Fatal(err)
	}
	if st, _ := config.LoadSettings(); st.StatusLine != nil {
		t.Fatal("not removed")
	}
}

func TestWorkingStatus(t *testing.T) {
	m := newModel(plainOpts())
	if got := m.workingStatus(3 * time.Second); got != "" {
		t.Fatalf("early: %q", got)
	}
	if got := m.workingStatus(12 * time.Second); got != " (12s)" {
		t.Fatalf("quiet: %q", got)
	}
	m.outChars = 516
	if got := m.workingStatus(7 * time.Second); got != " (7s · ↓ 129 tokens)" {
		t.Fatalf("tokens: %q", got)
	}
}

func TestKeybindings(t *testing.T) {
	for _, name := range []string{"enter", "esc", "tab", "shift+tab", "up", "down", "ctrl+a", "ctrl+j", "ctrl+u", "ctrl+z", "?"} {
		k, ok := keyMsgFor(name)
		if !ok || k.String() != name {
			t.Fatalf("%s → %q", name, k.String())
		}
	}
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	os.WriteFile(filepath.Join(home, "keybindings.json"), []byte(`{"bindings": {"ctrl+g": "submit", "ctrl+l": "none"}}`), 0o600)
	m := newModel(plainOpts())
	m.width = 100
	if k, bound, _, _ := m.boundKey(tea.KeyMsg{Type: tea.KeyCtrlG}); !bound || k.String() != "enter" {
		t.Fatalf("ctrl+g → %q", k.String())
	}
	if _, _, _, done := m.boundKey(tea.KeyMsg{Type: tea.KeyCtrlL}); !done {
		t.Fatal("ctrl+l not disabled")
	}
	os.WriteFile(filepath.Join(home, "keybindings.json"), []byte(`{"bindings": {"x": "submit"}}`), 0o600)
	m.keybindingsCommand()
	if !strings.Contains(stripANSI(strings.Join(m.history, "")), "bind keys with a modifier") {
		t.Fatal("plain character binding accepted")
	}
}

// TestPermissionsCommandNamesBypass: with bypass allowed (the default),
// /permissions shows it as the last stop of the shift+tab cycle.
func TestPermissionsCommandNamesBypass(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	o := plainOpts()
	o.AllowBypass = true
	m := newModel(o)
	m.width = 120
	m.permissionsCommand("list")
	out := stripANSI(strings.Join(m.history, ""))
	if !strings.Contains(out, "plan mode → bypass permissions)") {
		t.Fatalf("bypass missing from the cycle:\n%s", out)
	}
}

// TestInterruptAsksWhatNext: esc leaves "■ Interrupted, what should the
// Agent do?" in the transcript.
func TestInterruptAsksWhatNext(t *testing.T) {
	m := newModel(plainOpts())
	m.running = true
	m.interrupt()
	if out := stripANSI(strings.Join(m.history, "")); !strings.Contains(out, "■ Interrupted, what should the Agent do?") {
		t.Fatalf("interrupt marker:\n%s", out)
	}
}

// TestInterruptCancelsOnServer: stopping a turn must cancel the task on the
// daemon, not only close this terminal's stream. Closing the stream alone
// left the task RUNNING (and spending tokens) while the screen said
// "Interrupted", so a reattach showed it still at work and ctrl+c looked
// like it had only detached.
func TestInterruptCancelsOnServer(t *testing.T) {
	var cancelled []string
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/tasks/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/cancel") && r.Method == http.MethodPost {
			cancelled = append(cancelled, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/tasks/"), "/cancel"))
			_, _ = io.WriteString(w, `{}`)
			return
		}
		http.NotFound(w, r)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := newModel(plainOpts())
	m.opts.Client = client.New(srv.URL)
	m.running, m.taskID = true, "tsk_live"
	cmd := m.interrupt()
	if cmd == nil {
		t.Fatal("interrupt did not ask the server to cancel the turn")
	}
	if _, ok := cmd().(interruptFailMsg); ok {
		t.Fatal("cancel request failed")
	}
	if len(cancelled) != 1 || cancelled[0] != "tsk_live" {
		t.Fatalf("cancel requests: %v", cancelled)
	}
}
