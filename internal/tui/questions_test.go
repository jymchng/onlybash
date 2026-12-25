package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/core"
)

func questionEvent(qs ...map[string]any) *core.Event {
	list := make([]any, len(qs))
	for i, q := range qs {
		list[i] = q
	}
	return &core.Event{Type: "question.asked", TaskID: "tsk_1", Data: map[string]any{"approval_id": "apr_1", "questions": list}}
}

func q(question, header string, multi bool, labels ...string) map[string]any {
	opts := make([]any, len(labels))
	for i, l := range labels {
		opts[i] = map[string]any{"label": l, "description": l + " desc"}
	}
	return map[string]any{"question": question, "header": header, "multiSelect": multi, "options": opts}
}

func pressKeys(t *testing.T, m model, keys ...tea.KeyMsg) model {
	t.Helper()
	for _, k := range keys {
		if m.question != nil && m.question.ready {
			m.question.pauseEnds = time.Time{} // the person has seen it
		}
		mm, _ := m.Update(k)
		m = mm.(model)
	}
	return m
}

var (
	kDown  = tea.KeyMsg{Type: tea.KeyDown}
	kUp    = tea.KeyMsg{Type: tea.KeyUp}
	kRight = tea.KeyMsg{Type: tea.KeyRight}
	kEnter = tea.KeyMsg{Type: tea.KeyEnter}
	kSpace = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	kEsc   = tea.KeyMsg{Type: tea.KeyEsc}
)

func TestSingleQuestionFreeText(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	mm, _ := m.handleEvent(questionEvent(q("What should the project be called?", "Name", false, "Alpha", "Beta")))
	m = *mm
	if m.question == nil {
		t.Fatal("dialog did not open")
	}
	v := m.View()
	for _, w := range []string{"Ask · Name", "What should the project be called?", "❯ 1. Alpha", "Alpha desc", "3. Type something else", "enter to submit · esc to cancel"} {
		if !strings.Contains(v, w) {
			t.Fatalf("missing %q in:\n%s", w, v)
		}
	}
	m = pressKeys(t, m, kDown, kDown, kEnter) // Enter on empty free text waits
	if m.question == nil {
		t.Fatal("submitted an empty answer")
	}
	m = pressKeys(t, m, keyRunes("Gam"), keyRunes("ma"))
	if !strings.Contains(m.View(), "3. Gamma") {
		t.Fatalf("typed text not shown:\n%s", m.View())
	}
	m = pressKeys(t, m, kEnter)
	if m.question != nil {
		t.Fatal("dialog still open")
	}
	if h := strings.Join(m.history, ""); !strings.Contains(h, "● Answered OnlyBash's questions:\n  ⎿  · What should the project be called? → Gamma") {
		t.Fatalf("transcript:\n%s", h)
	}
}

func TestMultiQuestionReviewAndMultiSelect(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	mm, _ := m.handleEvent(questionEvent(
		q("Which UI library should we use?", "Library", false, "React", "Vue", "Svelte"),
		q("Which features do you want?", "Features", true, "Auth", "Search", "Dark mode"),
	))
	m = *mm
	if v := m.View(); !strings.Contains(v, "Ask [Library]  Features   Submit") || !strings.Contains(v, "←/→ to switch · enter to select") {
		t.Fatalf("tab bar:\n%s", v)
	}
	m = pressKeys(t, m, kEnter) // React, then the Features tab
	v := m.View()
	if !strings.Contains(v, "Library ✔") || !strings.Contains(v, "1. [ ] Auth") || !strings.Contains(v, "Next") || !strings.Contains(v, "space to toggle") {
		t.Fatalf("features tab:\n%s", v)
	}
	m = pressKeys(t, m, kSpace, kDown, kDown, kSpace)
	if v := m.View(); !strings.Contains(v, "[✔] Auth") || !strings.Contains(v, "[✔] Dark mode") || !strings.Contains(v, "[ ] Search") {
		t.Fatalf("toggles:\n%s", v)
	}
	m = pressKeys(t, m, kDown, kDown, kEnter) // Next → review
	v = m.View()
	if !strings.Contains(v, "Library:   React") || !strings.Contains(v, "Features:  Auth, Dark mode") || !strings.Contains(v, "❯ 1. Submit answers") {
		t.Fatalf("review:\n%s", v)
	}
	m = pressKeys(t, m, kEnter)
	h := strings.Join(m.history, "")
	if !strings.Contains(h, "· Which UI library should we use? → React\n     · Which features do you want? → Auth, Dark mode") {
		t.Fatalf("transcript:\n%s", h)
	}
}

func TestDeclineQuestions(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.running = true
	mm, _ := m.handleEvent(questionEvent(q("Pick a color?", "Color", false, "Red", "Blue")))
	m = *mm
	m = pressKeys(t, m, kRight, kEsc)
	if m.question != nil || m.running {
		t.Fatal("esc did not close the dialog and end the turn")
	}
	if h := strings.Join(m.history, ""); !strings.Contains(h, "● Declined to answer OnlyBash's questions:\n  ⎿  · Pick a color? (Red / Blue)") {
		t.Fatalf("transcript:\n%s", h)
	}
}

func TestAskToolHasNoRow(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width = 100
	mm, _ := m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "ask_user_question", "tool_call_id": "c1"}})
	m = *mm
	mm, _ = m.handleEvent(&core.Event{Type: "tool.end", Data: map[string]any{"tool": "ask_user_question", "tool_call_id": "c1", "summary": "User answered 1 question"}})
	m = *mm
	if h := strings.Join(m.history, ""); strings.Contains(h, "Ask_user_question") || strings.Contains(h, "User answered") {
		t.Fatalf("tool row rendered:\n%s", h)
	}
}

// A permission prompt is drawn as Claude Code's: titled by its header,
// the command on its own line, no free-text row; esc answers "No".
func TestPermissionPrompt(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	pq := q("touch b.txt\n\nDo you want to proceed?", "Bash command", false,
		"Yes", "Yes, and don't ask again for `touch` commands this session", "No, and tell OnlyBash what to do differently (esc)")
	pq["kind"] = core.QuestionPermission
	mm, _ := m.handleEvent(questionEvent(pq))
	m = *mm
	v := m.View()
	for _, w := range []string{"  Bash command\n", "  touch b.txt\n\n  Do you want to proceed?", "❯ 1. Yes", "3. No, and tell OnlyBash"} {
		if !strings.Contains(v, w) {
			t.Fatalf("missing %q in:\n%s", w, v)
		}
	}
	if strings.Contains(v, "Type something else") || strings.Contains(v, "Ask ·") {
		t.Fatalf("question-dialog chrome in a permission prompt:\n%s", v)
	}
	if m.question.rows() != 3 {
		t.Fatalf("rows = %d", m.question.rows())
	}
	s := m.question
	m = pressKeys(t, m, kEsc)
	if m.question != nil {
		t.Fatal("esc did not answer")
	}
	if a := s.answers()[pq["question"].(string)]; !strings.HasPrefix(a, "No") {
		t.Fatalf("esc answered %q", a)
	}
	if strings.Contains(strings.Join(m.history, ""), "Answered") {
		t.Fatal("permission answer echoed as questions")
	}
}

// A subagent's permission prompt (its question.asked, found by the agent
// poll) opens in front of the user, titled with the agent; answering it
// does not reopen it, and declining refuses that action without stopping
// main's turn.
func TestSubagentPermissionPromptShown(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height = 90, 30
	m.startTurn()
	m.taskID = "tsk_main"
	ask := &core.Event{TaskID: "tsk_child", Type: "question.asked", Data: map[string]any{
		"approval_id": "apr_1",
		"questions": []any{map[string]any{"question": "Do you want to run rm -rf build?", "header": "Bash command",
			"kind": "permission", "options": []any{map[string]any{"label": "Yes"}, map[string]any{"label": "No"}}}},
	}}
	entry := subagentEntry{TaskID: "tsk_child", Name: "scout", Background: true, State: core.TaskWaitingApproval, Asking: ask}
	next, _ := m.Update(subagentsLoadedMsg{entries: []subagentEntry{entry}})
	m = next.(model)
	if m.question == nil || m.question.agent != "scout" || m.question.taskID != "tsk_child" {
		t.Fatalf("prompt not opened for the subagent: %+v", m.question)
	}
	if v := m.View(); !strings.Contains(v, "Bash command · @scout") || !strings.Contains(v, "rm -rf build") {
		t.Fatalf("prompt view:\n%s", v)
	}
	next, _ = m.Update(keyMsg("esc"))
	m = next.(model)
	if m.question != nil || !m.running {
		t.Fatal("declining a subagent's prompt must keep main's turn running")
	}
	next, _ = m.Update(subagentsLoadedMsg{entries: []subagentEntry{entry}})
	m = next.(model)
	if m.question != nil {
		t.Fatal("an answered prompt reopened before its answer event arrived")
	}
}

// A number key on the dialog picks its numbered row: 1..N select an option
// as Enter does; the free-text row's number moves the cursor there so typing
// starts (digits typed on the free-text row are text, not picks).
func TestQuestionNumberKeysSelectOptions(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	mm, _ := m.handleEvent(questionEvent(
		q("Which UI library should we use?", "Library", false, "React", "Vue", "Svelte"),
		q("Which features do you want?", "Features", true, "Auth", "Search", "Dark mode"),
	))
	m = *mm
	// "2" picks Vue on the first question and advances to Features.
	m = pressKeys(t, m, keyRunes("2"))
	if m.question == nil || m.question.tab != 1 || !m.question.picked[0][1] {
		t.Fatalf("2 did not select Vue: %+v", m.question)
	}
	// "3" toggles the third feature (Dark mode) in multi-select.
	m = pressKeys(t, m, keyRunes("3"))
	if !m.question.picked[1][2] {
		t.Fatalf("3 did not toggle Dark mode: %+v", m.question.picked[1])
	}
	// "4" is the free-text row: it only moves the cursor there; typing "4x"
	// afterwards goes into the text (digits are text once the cursor is there).
	m = pressKeys(t, m, keyRunes("4"), keyRunes("4x"))
	if m.question.cursor[1] != 3 || m.question.other[1] != "4x" {
		t.Fatalf("free-text row: cursor=%d other=%q", m.question.cursor[1], m.question.other[1])
	}
}

// On the free-text row the typing cursor (█) shows even before any text is
// typed, whenever that row is selected.
func TestQuestionFreeTextShowsCursor(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	mm, _ := m.handleEvent(questionEvent(q("Name?", "Name", false, "Alpha", "Beta")))
	m = *mm
	// Move down to the free-text row (row 3: Alpha, Beta, free text).
	m = pressKeys(t, m, kDown, kDown)
	if v := m.View(); !strings.Contains(v, "3. Type something else█") {
		t.Fatalf("no cursor on the free-text row:\n%s", v)
	}
	m = pressKeys(t, m, keyRunes("Gam"))
	if v := m.View(); !strings.Contains(v, "3. Gam█") {
		t.Fatalf("cursor after typing:\n%s", v)
	}
}

// A digit past the numbered rows (the unnumbered Next row in multi-select, or
// anything beyond) is ignored — it never advances/submits.
func TestQuestionDigitBeyondNumberedRowsIgnored(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	mm, _ := m.handleEvent(questionEvent(q("Features?", "F", true, "Auth", "Search", "Dark")))
	m = *mm
	// Numbered rows: 1 Auth, 2 Search, 3 Dark, 4 Type something else; Next unnumbered.
	m = pressKeys(t, m, keyRunes("5"))
	if m.question == nil || m.question.tab != 0 || len(m.question.picked[0]) != 0 {
		t.Fatalf("5 hit the unnumbered Next row: %+v", m.question)
	}
}

func TestShiftTabCyclesPermissionWithQuestionOpen(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	m.opts.Permission = core.PermAuto
	mm, _ := m.handleEvent(questionEvent(q("Which approach?", "Approach", false, "One", "Two")))
	m = *mm
	if m.question == nil {
		t.Fatal("dialog did not open")
	}
	next, _ := m.Update(keyMsg("shift+tab"))
	m = next.(model)
	if m.opts.Permission != core.PermManual {
		t.Fatalf("mode = %q, want manual", m.opts.Permission)
	}
	if m.question == nil {
		t.Fatal("question dialog closed on shift+tab")
	}
}

// S61-9: the prompt for leaving the sandbox shows the whole command, also one
// long word the terminal would cut, and says so when it does not fit.
func TestUnsandboxedPromptHidesNothing(t *testing.T) {
	t.Parallel()
	show := func(command string) string {
		m := newModel(plainOpts())
		m.width, m.height = 60, 30
		pq := q(command+"\n\nThe agent says: Publish it.\n\nDo you want to proceed?", "Run outside the sandbox", false, "Yes, this once", "No, and tell OnlyBash what to do differently (esc)")
		pq["kind"], pq["action"] = core.QuestionPermission, "bash_unsandboxed"
		mm, _ := m.handleEvent(questionEvent(pq))
		return mm.View()
	}
	v := show("git${IFS}push;" + strings.Repeat("é", 100) + "rm${IFS}-rf")
	for _, w := range []string{"Run outside the sandbox", "git${IFS}push;", "rm${IFS}-rf", "The agent says: Publish it.", "1. Yes, this once", "2. No"} {
		if !strings.Contains(v, w) {
			t.Errorf("missing %q in:\n%s", w, v)
		}
	}
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "é") && lipgloss.Width(l) > 60 {
			t.Errorf("line too wide: %s", l)
		}
	}
	var lines []string
	for i := range 80 {
		lines = append(lines, fmt.Sprintf("line %d;", i))
	}
	m := newModel(plainOpts())
	m.width, m.height = 60, 30
	pq := q(strings.Join(lines, "\n")+"\n\nThe agent says: Publish it.\n\nDo you want to proceed?", "Run outside the sandbox", false, "Yes, this once", "No")
	pq["kind"], pq["action"] = core.QuestionPermission, "bash_unsandboxed"
	mm, _ := m.handleEvent(questionEvent(pq))
	m = *mm
	read := ""
	for range 30 {
		v = m.View()
		for _, w := range []string{"The agent says: Publish it.", "Do you want to proceed?", "1. Yes, this once"} {
			if !strings.Contains(v, w) || strings.Count(v, "\n") > 30 {
				t.Fatalf("missing %q, or %d lines:\n%s", w, strings.Count(v, "\n"), v)
			}
		}
		if read += v; strings.Contains(v, "the end") {
			break
		}
		if !strings.Contains(v, "pgdown to read on") {
			t.Fatalf("it does not say that there is more:\n%s", v)
		}
		m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyPgDown})
	}
	for _, l := range lines {
		if !strings.Contains(read, l) {
			t.Errorf("%q cannot be read", l)
		}
	}
}

// What is allowed is what runs: a permission question shows every space of a
// command and of the rule it would save, and lets a long one be read.
func TestPermissionQuestionIsExact(t *testing.T) {
	t.Parallel()
	ask := func(width int, command string) model {
		m := newModel(plainOpts())
		m.width, m.height = width, 40
		pq := q(command+"\n\nDo you want to proceed?", "Bash command", false, "Yes", "Yes, and don't ask again for `rm \"a  b\"`", "No")
		pq["kind"] = core.QuestionPermission
		pq["options"].([]any)[1].(map[string]any)["description"] = "saves Bash(rm \"c   d\") in x"
		mm, _ := m.handleEvent(questionEvent(pq))
		return *mm
	}
	for _, width := range []int{100, 60} {
		m := ask(width, "python3 - <<'E'\nif x:\n    if y:\n\tz()\nE\nrm \"a  b\"\necho 1\u202e2\r3")
		v := m.View()
		for _, w := range []string{"\n  if x:", "\n      if y:", "\n      z()", "\n  rm \"a  b\"", "again for `rm \"a  b\"`", "saves Bash(rm \"c   d\") in x", `echo 1\u202e2\u000d3`, "\n  Do you want to proceed?"} {
			if !strings.Contains(v, w) {
				t.Errorf("width %d: missing %q in:\n%s", width, w, v)
			}
		}
	}
	m := ask(100, "first\n"+strings.Repeat("x\n", 80)+"last")
	v := m.View()
	if !strings.Contains(v, "\n  first") || !strings.Contains(v, "pgdown to read on") || strings.Count(v, "\n") > 40 {
		t.Errorf("the start:\n%s", v)
	}
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyPgDown}, tea.KeyMsg{Type: tea.KeyPgDown}, tea.KeyMsg{Type: tea.KeyPgDown}, tea.KeyMsg{Type: tea.KeyPgDown})
	if v = m.View(); !strings.Contains(v, "\n  last") || !strings.Contains(v, "the end") {
		t.Errorf("the end:\n%s", v)
	}
}

// A command that ran outside the sandbox is marked, live and in a replay.
func TestOutsideSandboxIsMarked(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 100, 40
	for _, ev := range []*core.Event{
		{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "git push"}},
		{Type: "tool.end", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "summary": "ok", "unsandboxed": true}},
	} {
		mm, _ := m.handleEvent(ev)
		m = *mm
	}
	if v := m.View() + strings.Join(m.history, ""); !strings.Contains(v, "outside sandbox · ok") {
		t.Errorf("live:\n%s", v)
	}
	if s, _, _, _, _ := transcriptToolResult("bash", `{"exit_code":0,"stdout":"ok","unsandboxed":true}`); s != "outside sandbox · ok" {
		t.Errorf("replay: %q", s)
	}
}

// S74-6: with the choice that saves a rule, all of the rule is drawn in a
// narrow window and esc still means "No". What happened to it is told.
func TestPermissionPromptShowsSavedRule(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 60, 40
	rule := "Bash(cd packages/some-long-name/web && go test -run TestSomething ./internal/config)"
	pq := q("x\n\nDo you want to proceed?", "Bash command", false,
		"Yes", "Yes, and don't ask again for `go test` commands this session", "Yes, and don't ask again in this project", "No, and tell OnlyBash what to do differently (esc)")
	pq["kind"] = core.QuestionPermission
	pq["options"].([]any)[2].(map[string]any)["description"] = "saves " + rule + " in .onlybash/settings.local.json"
	mm, _ := m.handleEvent(questionEvent(pq))
	m = *mm
	if v := strings.Join(strings.Fields(m.View()), " "); !strings.Contains(v, "saves "+rule+" in .onlybash/settings.local.json") {
		t.Fatalf("the rule is cut:\n%s", m.View())
	}
	s := m.question
	m = pressKeys(t, m, kEsc)
	if a := s.answers()[pq["question"].(string)]; !strings.HasPrefix(a, "No") {
		t.Fatalf("esc answered %q", a)
	}
	for _, c := range []struct{ err, want string }{{"", "Saved Bash(make) in f"}, {"disk full", "Bash(make) was not saved, so you will be asked again: disk full"}} {
		mm, _ = m.handleEvent(&core.Event{Type: "permission.saved", Data: map[string]any{"rule": "Bash(make)", "file": "f", "error": c.err}})
		m = *mm
		if h := strings.Join(m.history, ""); !strings.Contains(h, c.want) {
			t.Errorf("no %q in:\n%s", c.want, h)
		}
	}
}

// An answer that is wider than the window wraps: what "don't ask again" is
// about stays readable.
func TestWideAnswerWraps(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 60, 30
	label := "Yes, and don't ask again for `kubectl rollout restart` commands this session"
	mm, _ := m.handleEvent(questionEvent(q("Do you want to proceed?", "Bash command", false, label, "No")))
	shown := mm.View()
	if !strings.Contains(strings.Join(strings.Fields(shown), " "), "1. "+label) {
		t.Errorf("the answer is not shown in full:\n%s", shown)
	}
	for line := range strings.Lines(shown) {
		if strings.Contains(line, "again") && lipgloss.Width(strings.TrimSpace(line)) > 60 {
			t.Errorf("line too wide: %q", line)
		}
	}
}

// A question of an MCP server names the server, never looks like a permission
// prompt, takes free text only where the form has it, and esc does not end the
// turn.
func TestServerQuestions(t *testing.T) {
	t.Parallel()
	server := func(q map[string]any, closed bool) map[string]any {
		q["kind"], q["from"], q["closed"] = "mcp_server", "git\x1b[2J", closed
		return q
	}
	for name, qs := range map[string][]map[string]any{
		"one":  {server(q("Allow OnlyBash to run rm?", "Confirm", false, "Accept", "Decline"), true)},
		"more": {server(q("Branch", "Branch", false, "main"), false), server(q("Push", "Push", false, "Yes", "No"), true)},
	} {
		m := newModel(plainOpts())
		m.width, m.height, m.running = 60, 40, true
		mm, _ := m.handleEvent(questionEvent(qs...))
		m = *mm
		view := m.renderQuestionSheet(60)
		if !strings.Contains(view, "MCP server git") || !strings.Contains(view, " asks\n") || !strings.Contains(view, "Answers go to this server") || strings.Contains(view, "\x1b[2J") {
			t.Errorf("%s:\n%s", name, view)
		}
		if free := strings.Contains(view, "Type something"); free != (name == "more") {
			t.Errorf("%s: free text %v:\n%s", name, free, view)
		}
		m = pressKeys(t, m, kEsc)
		if m.question != nil || !m.running {
			t.Errorf("%s: esc ended the turn", name)
		}
		if h := strings.Join(m.history, ""); !strings.Contains(h, "Declined to answer the MCP server git") {
			t.Errorf("%s: transcript:\n%s", name, h)
		}
	}
}

// A server's link is shown whole, and opened only after a yes.
func TestServerLink(t *testing.T) {
	link := "https://example.com/connect?state=" + strings.Repeat("0123456789", 12)
	for _, c := range []struct{ kind, url, answer, opened string }{
		{"mcp_server", link, core.AnswerOpenLink, link},
		{"mcp_server", link, "Decline", ""},
		{"mcp_server", "http://example.com/", core.AnswerOpenLink, ""},
		{"", link, core.AnswerOpenLink, ""}, // not a server's
	} {
		opened := ""
		openLinkWith = func(u string) error { opened = u; return nil }
		m := newModel(plainOpts())
		m.width, m.height, m.running = 60, 40, true
		ask := q("Sign in.\n\n"+c.url+"\n\nHost: example.com", "Confirm", false, core.AnswerOpenLink, "Decline")
		ask["kind"], ask["from"], ask["closed"], ask["url"] = c.kind, "git", true, c.url
		mm, _ := m.handleEvent(questionEvent(ask))
		m = *mm
		view := m.renderQuestionSheet(60)
		if joined := strings.NewReplacer("\n", "", " ", "").Replace(view); !strings.Contains(joined, c.url) || !strings.Contains(joined, "Host:example.com") || opened != "" {
			t.Errorf("opened %q before an answer:\n%s", opened, view)
		}
		m.question.pauseEnds = time.Time{}
		if c.answer == "Decline" {
			m = pressKeys(t, m, kDown)
		}
		m = pressKeys(t, m, kEnter)
		if m.question != nil || opened != c.opened {
			t.Errorf("%+v: opened %q", c, opened)
		}
	}
	openLinkWith = openInBrowser
}

// A server's field with several choices starts with its defaults and has no row
// for free text; space marks, and Next goes on.
func TestServerChoices(t *testing.T) {
	m := newModel(plainOpts())
	m.width, m.height, m.running = 60, 40, true
	ask := q("Parts", "Parts", true, "a", "b", "c")
	ask["kind"], ask["from"], ask["closed"] = "mcp_server", "git", true
	ask["options"].([]any)[0].(map[string]any)["selected"] = true
	mm, _ := m.handleEvent(questionEvent(ask))
	m = *mm
	m.question.pauseEnds = time.Time{}
	m = pressKeys(t, m, kDown, kSpace, kDown, kDown)
	if view := m.renderQuestionSheet(60); m.question.answer(0) != "a, b" || !strings.Contains(view, "❯    Next") {
		t.Errorf("%q\n%s", m.question.answer(0), view)
	}
	if m = pressKeys(t, m, kEnter); m.question != nil {
		t.Error("Next did not send the answer")
	}
}

// The server's call ended while the person was reading: the question goes.
func TestServerQuestionWithdrawn(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height, m.running = 80, 40, true
	ask := q("Branch", "Branch", false, "main")
	ask["kind"], ask["from"] = "mcp_server", "git"
	mm, _ := m.handleEvent(questionEvent(ask))
	mm, _ = mm.handleEvent(&core.Event{Type: "question.answered", TaskID: "tsk_1", Data: map[string]any{"approval_id": "apr_1", "withdrawn": true}})
	if h := strings.Join(mm.history, ""); mm.question != nil || !mm.running || !strings.Contains(h, "git no longer waits for an answer") {
		t.Errorf("open %v, running %v:\n%s", mm.question != nil, mm.running, h)
	}
}
