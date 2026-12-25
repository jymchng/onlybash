package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #391: faults found in a day of use.

// Esc stops a turn and leaves on screen what was there, also when two fast
// ones arrive as one key.
func TestEscKeepsWhatWasShown(t *testing.T) {
	for _, alt := range []bool{false, true} {
		m := newModel(plainOpts())
		m.running = true
		for _, ev := range []*core.Event{
			{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "make", "arguments": `{"command":"make"}`}},
			{Type: "tool.output", Data: map[string]any{"tool_call_id": "c1", "tail": "compiling"}},
			{Type: "model.delta", Data: map[string]any{"text": "the first half", "turn": 1.0}},
		} {
			next, _ := m.handleEvent(ev)
			m = *next
		}
		m = update(t, m, tea.KeyMsg{Type: tea.KeyEsc, Alt: alt})
		out := stripANSI(strings.Join(m.history, ""))
		for _, want := range []string{"compiling", "the first half", "■ Interrupted"} {
			if !strings.Contains(out, want) {
				t.Errorf("alt %v: no %q in\n%s", alt, want, out)
			}
		}
		m.running = true // the next turn is not running that command
		if out := stripANSI(m.conversationBody()); strings.Count(out, "compiling") != 1 {
			t.Errorf("alt %v: the stopped command shows in the next turn:\n%s", alt, out)
		}
	}
}

// A shell-mode line is a line the person typed, not the text the model gets.
func TestShellLineReopened(t *testing.T) {
	d := shellDoneMsg{command: "ls -x\nid", stdout: "a.txt\nb.txt\n", stderr: "oh no\n", exitCode: 2}
	input := shellTurnInput(d)
	out := PlainTranscript([]map[string]any{{"role": "user", "content": input}}, 80)
	if out != "! ls -x\n  id\n  ⎿  a.txt\n     b.txt\n     oh no\n\n" {
		t.Errorf("%q", out)
	}
	if got := typedPrompt(input); got != "!"+d.command {
		t.Errorf("%q", got)
	}
	if back, ok := shellTurn(input); !ok || back.exitCode != 2 {
		t.Errorf("%+v %v", back, ok)
	}
	for _, text := range []string{"hi", shellTurnHead} {
		if typedPrompt(text) != text {
			t.Errorf("%q", text)
		}
	}
}

// Both can be rewound to: the line is back as it was typed, and a summary,
// which nobody typed, puts nothing in the input.
func TestRewindToWhatNobodyTyped(t *testing.T) {
	for content, want := range map[string]string{
		shellTurnInput(shellDoneMsg{command: "ls"}): "!ls",
		summaryText: "",
	} {
		m, s := rewindModel(t)
		s.old = true
		s.entries[2] = map[string]any{"role": "user", "content": content}
		m = do(t, m, m.rewindCommand("2 conversation"))
		if s.puts != 1 || len(s.entries) != 2 || m.input.Value() != want {
			t.Errorf("puts %d, %d entries, input %q, want %q", s.puts, len(s.entries), m.input.Value(), want)
		}
		if out := screen(m); strings.Contains(out, "back in the input") != (want != "") || !strings.Contains(out, "Rewound") {
			t.Errorf("%s", out)
		}
	}
}

const summaryText = "This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\nSummary:\nWe fixed the parser."

// The summary of a compaction is not a prompt.
func TestSummaryReopened(t *testing.T) {
	const text = summaryText
	out := PlainTranscript([]map[string]any{{"role": "user", "content": text}}, 100)
	if strings.Contains(out, "❯") || !strings.Contains(out, "● Summary of earlier messages (they were compacted)\n  ⎿  We fixed the parser.") {
		t.Errorf("%s", out)
	}
	if out = PlainTranscript([]map[string]any{{"role": "user", "content": text, "task_id": "tsk_1"}}, 100); !strings.Contains(out, "❯ This session") {
		t.Errorf("a person's own prompt: %s", out)
	}
}
