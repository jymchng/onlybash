package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// lastPlanIn is a model of an idle conversation whose last plan is two steps.
func lastPlanIn(t *testing.T, width int) (model, func(string) []map[string]any) {
	t.Helper()
	c, sent := recordingClient(t)
	m := newModel(plainOpts())
	m.opts.Client = client.New(c)
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	m = next.(model)
	m.input.Focus()
	m.lastPlan = "# Steps\n\n1. Read the parser\n2. Mend it"
	return m, sent
}

// Card #504: "/plan open" sent the word "open" to the model as a prompt.
func TestPlanOpen(t *testing.T) {
	for _, width := range []int{140, 60} {
		m, _ := lastPlanIn(t, width)
		m.lastPlan = ""
		if m, _ = sendLine(t, m, "/plan open"); m.running || !strings.Contains(stripANSI(strings.Join(m.history, "")), "No plan written yet") {
			t.Errorf("without a plan: %s", stripANSI(strings.Join(m.history, "")))
		}
		m.lastPlan = "# Steps\n\n1. Read the parser\n2. Mend it"
		was := m.opts.Permission
		if m, _ = sendLine(t, m, "/plan open"); m.running || m.opts.Permission != was || m.planBeside() != (width == 140) || m.planFull() != (width == 60) {
			t.Fatalf("%d: running %v, %s, beside %v", width, m.running, m.opts.Permission, m.planBeside())
		}
		if v := stripANSI(m.View()); !strings.Contains(v, "4 2. Mend it") || !strings.Contains(v, "❯ 1 # Steps") {
			t.Error(v)
		}
		if m = pressKeys(t, m, kEsc); m.planBeside() || m.planFull() || strings.Contains(stripANSI(m.View()), "Mend it") {
			t.Error("Esc does not close it")
		}
	}
}

// From /plan open the plan is carried out after a choice of the mode, and
// comments and changes go to the model as one message.
func TestPlanGoesOnFromThePanel(t *testing.T) {
	for _, width := range []int{140, 60} {
		m, sent := lastPlanIn(t, width)
		m.opts.Permission = core.PermManual
		m, _ = sendLine(t, m, "/plan open")
		m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyTab})
		if m.question == nil || m.question.questions[0].Options[0].Label != "Yes, and manually approve edits" {
			t.Fatalf("%d: %+v", width, m.question)
		}
		m = answerWith(t, m, kEnter)
		if in := sent("tasks"); !m.running || m.opts.Permission != core.PermManual || len(in) != 1 || !strings.Contains(asText(in[0]), `Implement the following plan:\n\n# Steps`) {
			t.Fatalf("%d: running %v, %s, %v", width, m.running, m.opts.Permission, in)
		}

		m, sent = lastPlanIn(t, width)
		m, _ = sendLine(t, m, "/plan open")
		m = pressKeys(t, m, kDown, kDown, keyRunes("which one"), kEnter)
		next, _ := m.Update(planEditedMsg{text: "# Steps\n\n0. Look\n1. Read the parser"})
		m = next.(model)
		m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyTab})
		m = answerWith(t, m, kEnter)
		in := sent("tasks")
		if len(in) != 1 || m.opts.Permission == core.PermAcceptEdits {
			t.Fatalf("%d: %v", width, in)
		}
		for _, want := range []string{`replaces yours:\n\n# Steps\n\n0. Look`, `Line 4 (\"1. Read the parser\"): which one`, "Do not carry it out yet"} {
			if !strings.Contains(asText(in[0]), want) {
				t.Errorf("%d: no %q in %s", width, want, asText(in[0]))
			}
		}
	}
}

// The first answer is never looser than the mode that is on.
func TestPlanModesAreNoLooser(t *testing.T) {
	for now, want := range map[core.PermissionMode]core.PermissionMode{
		core.PermManual: core.PermManual, core.PermAcceptEdits: core.PermAcceptEdits, core.PermAuto: core.PermAuto,
		core.PermDontAsk: core.PermDontAsk, core.PermBypass: core.PermBypass, core.PermPlan: core.PermAcceptEdits,
	} {
		m := newModel(plainOpts())
		m.opts.Permission = now
		options, modes := m.goOnModes()
		if got := modes[options[0].Label]; got != want {
			t.Errorf("%s: %q leads to %s", now, options[0].Label, got)
		}
		for _, o := range options {
			if modes[o.Label] == "" {
				t.Errorf("%s: %q leads nowhere", now, o.Label)
			}
		}
	}
}

func TestPlanWaitsForTheTurn(t *testing.T) {
	m, sent := lastPlanIn(t, 140)
	m.running = true
	if m, _ = sendLine(t, m, "/plan open"); !m.planBeside() || len(m.queued) != 0 {
		t.Fatalf("it waits for the turn: %q", m.queued)
	}
	if m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyTab}); m.question != nil || len(sent("tasks")) != 0 {
		t.Error("asked while a turn runs")
	}
	m.running = false
	m = pressKeys(t, m, tea.KeyMsg{Type: tea.KeyLeft})
	if m.side.plan.focus || !m.planBeside() {
		t.Fatal("left does not give the keys back")
	}
	if m = pressKeys(t, m, keyRunes("hi")); m.input.Value() != "hi" || m.side.plan.typing {
		t.Errorf("typed %q", m.input.Value())
	}
	m.input.Reset()
	if m = pressKeys(t, m, kEnter); m.question == nil {
		t.Fatal("Enter in the empty prompt asks nothing")
	}
	m = answerWith(t, m, kEsc)
	if m.question != nil || m.running || len(sent("tasks")) != 0 {
		t.Error("Esc sent something")
	}
}

// A conversation that is opened again still has its plan, as it was left.
func TestPlanOfAResumedConversation(t *testing.T) {
	call := func(id, plan string) map[string]any {
		return map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": id, "name": "exit_plan_mode", "arguments": asText(map[string]string{"plan": plan})}}}
	}
	result := func(id, content string) map[string]any {
		return map[string]any{"role": "tool", "name": "exit_plan_mode", "tool_call_id": id, "content": content}
	}
	head := "\nThe user changed the plan before answering. This version replaces yours:\n\n"
	for want, entries := range map[string][]map[string]any{
		"":        {{"role": "user", "content": "hi"}},
		"2. last": {call("a", "1. first"), result("a", `{"error":"no"}`), call("b", "2. last"), result("b", `{"approved":true,"message":"yes"}`), {"role": "assistant", "content": "done"}},
		"3. mine": {call("a", "1. first"), result("a", asText(map[string]any{"approved": true, "message": "Approved." + head + "3. mine\n\n Carry out the plan now."}))},
		"4. mine": {call("a", "1. first"), result("a", asText(map[string]any{"error": "Not yet." + head + "4. mine\n\n\nRevise the plan (still in plan mode) and present it again."}))},
	} {
		o := plainOpts()
		o.History = entries
		if m := newModel(o); m.lastPlan != want {
			t.Errorf("%q, want %q", m.lastPlan, want)
		}
	}
}
