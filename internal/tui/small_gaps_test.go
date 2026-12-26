package tui

// Card #444: small things of Claude Code's public documentation.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// afterwards runs a command and those it holds, but no timers.
func afterwards(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				afterwards(c)
			}
		}
	case <-time.After(500 * time.Millisecond):
	}
}

func TestQuestionGoesOnWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	tick := func(m model) model {
		next, cmd := m.Update(countdownMsg{})
		afterwards(cmd)
		return next.(model)
	}
	open := func(setting string, change func(*model)) (model, func() []string) {
		m, calls := clearModel(t)
		s := &config.Settings{}
		if err := json.Unmarshal([]byte(`{"askUserQuestionTimeout":"`+setting+`"}`), s); err != nil {
			t.Fatal(err)
		}
		m.opts.Screen = s
		m.notify.focus = focusUnknown
		if change != nil {
			change(&m)
		}
		ev := questionEvent(q("Which parts?", "Parts", true, "Auth", "Search"), q("Which name?", "Name", false, "Alpha", "Beta"))
		next, _ := m.handleEvent(ev)
		next.settleQuestion()
		return tick(*next), calls
	}
	ago := func(m *model, d time.Duration) { m.question.idleSince = time.Now().Add(-d) }
	answered := func(calls func() []string) string {
		for _, c := range calls() {
			if strings.Contains(c, "/v1/approvals/apr_1/answer") {
				return c
			}
		}
		return ""
	}

	m, calls := open("60s", nil)
	if !m.counting {
		t.Fatal("no clock runs")
	}
	m = pressKeys(t, m, kSpace) // Auth
	ago(&m, 30*time.Second)
	if m = tick(m); m.question == nil || strings.Contains(stripANSI(m.View()), "without an answer") {
		t.Fatalf("closed, or counting down, after 30 s:\n%s", stripANSI(m.View()))
	}
	ago(&m, 45*time.Second)
	if v := stripANSI(m.View()); !strings.Contains(v, "OnlyBash goes on without an answer in 0:15 · any key to wait") {
		t.Fatalf("no countdown for the last 20 s:\n%s", v)
	}
	m = pressKeys(t, m, kDown)
	if strings.Contains(stripANSI(m.View()), "without an answer") {
		t.Fatal("a key does not start the time again")
	}
	ago(&m, 61*time.Second)
	m = tick(m)
	h := stripANSI(strings.Join(m.history, ""))
	if m.question != nil || !strings.Contains(h, "Nobody answered for 60s") || !strings.Contains(h, "Which parts? → Auth") {
		t.Fatalf("open: %v\n%s", m.question != nil, h)
	}
	if got := answered(calls); !strings.Contains(got, `"by":"timeout"`) || !strings.Contains(got, `"Which parts?":"Auth"`) {
		t.Errorf("sent %q", got)
	}

	// While the window has the focus the clock stands.
	m, _ = open("60s", func(m *model) { m.notify.focus = focusHere })
	ago(&m, 2*time.Minute)
	if m = tick(m); m.question == nil {
		t.Error("closed in front of the person")
	}
	m = update(t, m, tea.BlurMsg{})
	if m = tick(m); m.question == nil {
		t.Error("the time counts from when they left")
	}

	for name, m := range map[string]model{
		"never": first(open("never", nil)), "no setting": first(open("", nil)), "another value": first(open("3h", nil)),
		"screen reader": first(open("60s", func(m *model) { m.opts.ScreenReader = "x" })),
	} {
		ago(&m, 24*time.Hour)
		if m = tick(m); m.question == nil {
			t.Errorf("%s: closed", name)
		}
	}
	// A permission waits for ever.
	m, _ = clearModel(t)
	m.opts.Screen = &config.Settings{}
	_ = json.Unmarshal([]byte(`{"askUserQuestionTimeout":"60s"}`), m.opts.Screen)
	next, _ := m.handleEvent(&core.Event{Type: "question.asked", Data: map[string]any{"approval_id": "apr_1", "questions": []core.Question{{
		Kind: core.QuestionPermission, Question: "rm x", Options: []core.QuestionOption{{Label: "Yes"}, {Label: "No"}}}}}})
	next.settleQuestion()
	m = *next
	ago(&m, 24*time.Hour)
	if m = tick(m); m.question == nil {
		t.Error("a permission was closed")
	}
}

func first(m model, _ func() []string) model { return m }

func TestGoalEndedByItsLimit(t *testing.T) {
	t.Parallel()
	m, calls := clearModel(t)
	m.goal = &goalState{cond: "tests pass, or stop after 20 turns", set: time.Now().Add(-3 * time.Minute), turns: 19, acked: true}
	m.goal.acked = false
	afterwards(m.afterTurnGoal(nil))
	if got := strings.Join(calls(), "\n"); !strings.Contains(got, "20 turns") || !strings.Contains(got, "Spent on it so far: 3m 0s · 20 turns") {
		t.Errorf("the check is not told how far it is: %s", got)
	}
	m.goal.checking = true
	m.applyGoalCheck(goalCheckedMsg{res: &client.GoalCheck{Met: true, Limit: true, Reason: "Two tests still fail."}})
	h := strings.Join(m.history, "")
	if m.goal != nil || !strings.Contains(h, "Goal ended by its own stop rule (3m") || !strings.Contains(h, "Two tests still fail.") || strings.Contains(h, "achieved") {
		t.Errorf("said\n%s", h)
	}
}

func TestCdCompletesFolders(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, d := range []string{"project/sub one", "Proto", ".hidden", "other", "../" + filepath.Base(home) + "/docs"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "profile.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	start := func(text string) model {
		m := newModel(plainOpts())
		m.width, m.height = 100, 30
		m.input.Focus()
		m.input.SetValue(text)
		m.input.CursorEnd()
		m.syncMenus()
		return m
	}
	rows := func(m model) (out []string) {
		if m.mentionOpen {
			for _, r := range m.mentionTargets(activeToken(m.input.Value())) {
				out = append(out, r.Token)
			}
		}
		return out
	}
	slash := filepath.ToSlash(dir)
	for typed, want := range map[string]string{
		"/cd ": "Proto/ other/ project/", "/cd pro": "Proto/ project/", "/cd .h": ".hidden/", "/cd project/": "project/sub one/", "/cd ~/": "~/docs/",
		"/cd " + slash + "/o": slash + "/other/", "/cd zzz": "", "/cd none/x": "", "/cdx pro": "",
	} {
		if m := start(typed); strings.Join(rows(m), " ") != want || m.menuOpen {
			t.Errorf("%q offers %q, want %q (commands: %v)", typed, rows(m), want, m.menuOpen)
		}
	}
	m := start("/cd pro")
	if !strings.Contains(stripANSI(m.View()), "project/") {
		t.Errorf("not on the screen:\n%s", stripANSI(m.View()))
	}
	m = pressAll(t, m, "down", "tab")
	if got := m.input.Value(); got != "/cd project/" || strings.Join(rows(m), " ") != "project/sub one/" {
		t.Fatalf("Tab gave %q, then offers %q", got, rows(m))
	}
	if m = pressAll(t, m, "tab"); m.input.Value() != "/cd project/sub one/" {
		t.Fatalf("again: %q", m.input.Value())
	}
	// Enter goes to what is typed.
	m = pressAll(t, start("/cd other"), "enter")
	if h := stripANSI(strings.Join(m.history, "")); m.input.Value() != "" || !strings.Contains(h, "/cd other") {
		t.Errorf("Enter left %q: %s", m.input.Value(), h)
	}
	m = start("/cd ")
	m.opts.RemoteServer = true
	if len(rows(m)) != 0 {
		t.Error("folders of this computer for a server on another one")
	}
}

func bindKeys(t *testing.T, blocks string) (model, keyFile) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "keybindings.json"), []byte(`{"bindings":[`+blocks+`]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := readKeybindings()
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.input.Focus()
	return m, f
}

func TestKeybindingsInDialogs(t *testing.T) {
	m, f := bindKeys(t, `
{"context":"Confirmation","bindings":{"y":"confirm:yes","n":"confirm:no","ctrl+n":"confirm:next"}},
{"context":"Select","bindings":{"w":"select:next","ctrl+y":"select:accept","ctrl+w":"select:cancel"}},
{"context":"Transcript","bindings":{"x":"transcript:exit"}},
{"context":"Tabs","bindings":{"ctrl+n":"tabs:next"}},
{"context":"DiffDialog","bindings":{"x":"diff:dismiss"}},
{"context":"MessageSelector","bindings":{"o":"select:cancel"}},
{"context":"EffortSlider","bindings":{"=":"effortSlider:increaseEffort"}},
{"context":"ModelPicker","bindings":{"alt+s":"modelPicker:thisSessionOnly"}},
{"context":"Task","bindings":{"alt+b":"task:background"}},
{"context":"Footer","bindings":{"alt+c":"footer:clearSelection"}},
{"context":"Scroll","bindings":{"ctrl+p":"scroll:pageUp"}},
{"context":"Help","bindings":{"alt+h":"help:dismiss"}},
{"context":"Settings","bindings":{"ctrl+q":"confirm:no"}},
{"context":"Pane","bindings":{"x":"pane:exit"}}`)
	if len(f.not) != 1 || !strings.Contains(f.not[0], "context Pane") {
		t.Errorf("without effect: %q", f.not)
	}
	ask := func(m model, qs ...map[string]any) model {
		next, _ := m.handleEvent(questionEvent(qs...))
		m = *next
		m.settleQuestion()
		return m
	}
	permission := func(m model) model {
		p := q("rm x", "Bash", false, "Yes", "No")
		p["kind"] = core.QuestionPermission
		return ask(m, p)
	}
	press := func(m model, keys ...string) model {
		t.Helper()
		for _, k := range keys {
			m = pressKeys(t, m, keyMsg(k))
		}
		return m
	}
	if d := press(permission(m), "ctrl+n"); d.question == nil || d.question.cursor[0] != 1 {
		t.Error("confirm:next")
	}
	if d := press(permission(m), "y"); d.question != nil {
		t.Error("confirm:yes")
	}
	if d := press(permission(m), "n"); d.question != nil {
		t.Error("confirm:no")
	}
	// In a field a letter is text; ctrl+y is not.
	d := press(ask(m, q("Which?", "Name", false, "Alpha", "Beta")), "w", "w", "w", "y", "w", "n")
	if d.question == nil || d.question.other[0] != "wywn" {
		t.Fatalf("typed: %+v", d.question)
	}
	if d = press(d, "ctrl+y"); d.question != nil {
		t.Error("select:accept in the field")
	}

	open := func(command string) model {
		c := m
		c.execCommandArgs(command, "")
		return c
	}
	if d := open("/model"); d.picker == nil || press(d, "ctrl+w").picker != nil {
		t.Error("select:cancel in /model")
	} else if d = press(d, "w"); d.picker == nil || d.picker.filter != "w" {
		t.Error("a letter filters the models")
	}
	if d := open("/status"); d.info == nil {
		t.Fatal("no /status")
	} else if at := d.info.tab; press(d, "ctrl+n").info.tab == at {
		t.Error("tabs:next")
	} else if press(d, "ctrl+q").info != nil {
		t.Error("confirm:no in Settings")
	}
	d = m
	d.transcript = &transcriptView{}
	if press(d, "x").transcript != nil {
		t.Error("transcript:exit")
	}
	d = m
	d.diff = &diffPanel{}
	if press(d, "x").diff != nil {
		t.Error("diff:dismiss")
	}
	d = m
	d.rewindPanel = &rewindSheet{plan: &snapshot.Result{}}
	if press(d, "o").rewindPanel != nil {
		t.Error("the message selector's own key")
	}
	d = m
	d.info = &infoSheet{tabs: []string{"Effort"}, effort: &effortSlider{levels: []string{"low", "high"}}}
	if press(d, "=").info.effort.sel != 1 {
		t.Error("effortSlider:increaseEffort")
	}
	d = m
	d.bgFocus = true
	if press(d, "alt+c").bgFocus {
		t.Error("footer:clearSelection")
	}
	d = m
	d.showHelp = true
	if press(d, "alt+h").showHelp {
		t.Error("help:dismiss")
	}
	// None of it holds at the prompt.
	if d := press(m, "y", "x", "o"); d.input.Value() != "yxo" {
		t.Errorf("typed %q", d.input.Value())
	}
}

func TestSyntaxColoursOfDiffs(t *testing.T) {
	patch := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-if 1\n+if 2\n"
	for value, on := range map[string]bool{"": true, "1": true, "false": false, "0": false} {
		t.Setenv("ONLYBASH_SYNTAX_HIGHLIGHT", value)
		f := parsePatch(patch)[0]
		if f.scan(); (f.code != nil) != on {
			t.Errorf("%q: coloured %v", value, f.code != nil)
		}
		if codeLangOf("go") == 0 {
			t.Errorf("%q: answers lost their colours", value)
		}
	}
}

func TestThemePicker(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Chdir(t.TempDir())
	t.Cleanup(func() { SetTheme("dark"); codeOff.Store(false) })
	SetTheme("dark")
	m := newModel(colourOpts())
	m.width, m.height = 100, 40
	open := func() { m.execCommandArgs("/theme", "") }
	saved := func() string { b, _ := os.ReadFile(filepath.Join(home, "settings.json")); return string(b) }
	open()
	v := stripANSI(m.View())
	for _, want := range []string{"Dark mode", "Light mode", "❯ ", "Syntax highlighting on", "ctrl+t", "esc"} {
		if !strings.Contains(v, want) {
			t.Fatalf("no %q in\n%s", want, v)
		}
	}
	m = pressAll(t, m, "down")
	if themeName() == "dark" {
		t.Error("the marked theme is not shown")
	}
	if m = pressAll(t, m, "esc"); themeName() != "dark" || strings.Contains(saved(), "theme") {
		t.Errorf("after esc %s, saved %s", themeName(), saved())
	}
	open()
	m = pressAll(t, m, "down", "enter")
	if themeName() == "dark" || !strings.Contains(saved(), themeName()) || strings.Contains(stripANSI(m.View()), "ctrl+t") {
		t.Errorf("after enter %s, saved %s", themeName(), saved())
	}
	open()
	m = pressAll(t, m, "ctrl+t")
	if codeLangOf("go") != 0 || !strings.Contains(saved(), `"syntaxHighlightingDisabled": true`) || !strings.Contains(stripANSI(m.View()), "Syntax highlighting off") {
		t.Errorf("ctrl+t: %s\n%s", saved(), stripANSI(m.View()))
	}
	if m = pressAll(t, m, "ctrl+t"); codeLangOf("go") == 0 || strings.Contains(saved(), "Disabled\": true") {
		t.Errorf("and back: %s", saved())
	}
}

func TestMoreNotificationKinds(t *testing.T) {
	t.Parallel()
	said := func(cmd tea.Cmd, calls func() []string, want string) {
		t.Helper()
		afterwards(cmd)
		if got := strings.Join(hookCalls(calls()), "\n"); !strings.Contains(got, `"kind":"`+want+`"`) {
			t.Errorf("no %s in %q", want, got)
		}
	}
	long := time.Now().Add(-time.Hour)
	for kind, url := range map[string]string{"elicitation_dialog": "", "elicitation_url_dialog": "https://example.com"} {
		m, calls := clearModel(t)
		m.notify = &notifier{lastKey: long}
		m.openQuestions(&core.Event{Data: map[string]any{"approval_id": "apr_1", "questions": []core.Question{{Kind: core.QuestionServer, From: "s", URL: url,
			Question: "x", Options: []core.QuestionOption{{Label: "a"}, {Label: "b"}}}}}})
		said(m.sendHookNotice(hookNoticeMsg{kind: "permission_prompt", asked: "apr_1", conv: m.conv, since: long}), calls, kind)
	}
	for _, slept := range []bool{false, true} {
		m, calls := clearModel(t)
		now := time.Now()
		w := &limitWait{ends: now.Add(-time.Minute), seen: now, turn: m.turn, session: m.sessionID}
		want := "quota_auto_resume_fired"
		if slept {
			w.seen, want = now.Add(-time.Hour), "quota_auto_resume_stale"
		}
		m.aside.limits.wait = w
		said(m.lookAtLimit(w, now), calls, want)
	}
}
