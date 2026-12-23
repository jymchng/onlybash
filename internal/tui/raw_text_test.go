package tui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// hostile is a name with every kind of character that can act on a terminal.
// Its clipboard text is harmless.
const hostile = "zqx\x1b]52;c;eA==\acd\x1b[2J\u009b2J\u009d0;t\u009c\x9b\r\b\u202eef\u2066gh"

var colour = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

// drivesTerminal names the first character of a screen that is no text,
// colour, newline or tab, or "".
func drivesTerminal(screen string) string {
	for i, r := range colour.ReplaceAllString(screen, "") {
		if r != '\n' && r != '\t' && unicode.IsControl(r) || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return fmt.Sprintf("%U at %d", r, i)
		}
	}
	return ""
}

// Card #163: nothing from outside reaches the screen as a control sequence.
func TestOutsideTextOnTheScreen(t *testing.T) {
	event := func(typ string, data map[string]any) func(*model) {
		return func(m *model) {
			m.running = true
			next, _ := m.handleEvent(&core.Event{Type: typ, Data: data})
			*m = next.(model)
		}
	}
	for name, set := range map[string]func(*model){
		"folder and model": func(m *model) {
			m.opts.Workspace, m.opts.Model = "/src/"+hostile, hostile
			m.history, m.rc = []string{headerMarker}, &renderCache{}
		},
		"session title": func(m *model) { m.opts.SessionTitle = hostile },
		"model text": func(m *model) {
			m.running = true
			m.finishTurn(nil, &client.TaskResult{Output: hostile}, nil)
		},
		"streamed text":  func(m *model) { m.running, m.answer = true, hostile },
		"provider error": func(m *model) { m.finishTurn(nil, nil, errors.New(hostile)) },
		"prompt from another client": func(m *model) {
			m.history = append(m.history, RenderUserTurn(m.opts, hostile))
		},
		"shell output": func(m *model) {
			m.history = append(m.history, RenderShellCommand(m.opts, hostile), RenderShellOutput(m.opts, shellDoneMsg{stdout: hostile, stderr: hostile}, 100))
		},
		"live output": func(m *model) {
			m.running, m.fgShell, m.liveTails = true, "c1", map[string]string{"c1": hostile}
		},
		"command in a tool call": event("tool.start", map[string]any{"tool": "bash", "tool_call_id": "c1", "command": hostile}),
		"command output": func(m *model) {
			event("tool.start", map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "ls"})(m)
			event("tool.end", map[string]any{"tool": "bash", "tool_call_id": "c1", "summary": hostile, "output": []any{hostile}, "stderr": []any{hostile}})(m)
		},
		"MCP tool":    event("tool.start", map[string]any{"tool": "mcp__" + hostile, "tool_call_id": "c1", "arguments": "{}"}),
		"todo":        func(m *model) { m.running, m.todos = true, []todoItem{{Content: hostile, Status: "pending"}} },
		"status line": func(m *model) { m.statusText = hostile },
		"toast":       func(m *model) { m.toast, m.toastUntil = hostile, time.Now().Add(time.Minute) },
		"question":    func(m *model) { askHostile(m, hostile) },
		"agents hub": func(m *model) {
			*m = agentModel()
			next, _ := m.Update(agentHubLoadedMsg{sessions: []hubSession{{SessionID: "ses_1", Title: hostile, Name: hostile, Directory: hostile, Brief: hostile}}})
			*m = next.(model)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newModel(Options{Workspace: "/src/web", Model: "m1", Out: os.Stdout})
			next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
			m = next.(model)
			set(&m)
			view := m.View()
			if !strings.Contains(view, "zqx") {
				t.Fatalf("the text is not on the screen: %q", view)
			}
			if bad := drivesTerminal(view); bad != "" {
				t.Errorf("%s in %q", bad, view)
			}
		})
	}
}

func askHostile(m *model, text string) {
	m.running = true
	m.openQuestions(&core.Event{Data: map[string]any{"approval_id": "apr_1", "questions": []core.Question{{
		Kind: core.QuestionPermission, Header: "Bash command", Question: text + "\n\nDo you want to proceed?",
		Options: []core.QuestionOption{{Label: "Yes"}, {Label: text, Description: text}, {Label: "No"}}}}}})
}

// The header names the folder as it is, hidden characters included.
func TestHeaderWritesHiddenCharactersOut(t *testing.T) {
	for _, width := range []int{0, 30, 60, 200} {
		got := RenderHeader(Options{Plain: true, Workspace: "/w/a\x1bb", Model: "m\u009b"}, width)
		if drivesTerminal(got) != "" || !strings.Contains(got, `a\u001bb`) {
			t.Errorf("width %d: %q", width, got)
		}
	}
	if got := RenderHeader(Options{Plain: true, Workspace: "/w/проект 👩\u200d💻"}, 0); !strings.Contains(got, "/w/проект 👩\u200d💻") {
		t.Errorf("an ordinary name changed: %q", got)
	}
}

// A command cannot hide a part of itself from the person who approves it:
// neither with invisible colours nor by writing over it.
func TestPermissionPromptShowsHiddenCommand(t *testing.T) {
	m := newModel(Options{Out: os.Stdout, Workspace: "/w"})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	m = next.(model)
	askHostile(&m, "echo ok \x1b[8m; touch hidden\x1b[0m\rls")
	view := m.View()
	for _, want := range []string{`\u001b[8m; touch hidden\u001b[0m`, `\u000dls`} {
		if !strings.Contains(view, want) {
			t.Errorf("%q is not shown in %q", want, stripANSI(view))
		}
	}
}

// Colours in command output are kept as they were.
func TestCommandColoursStay(t *testing.T) {
	m := newModel(Options{Out: os.Stdout, Workspace: "/w"})
	m.history = append(m.history, "\x1b[32mok\x1b[0m\x1b[1A pkg\n")
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 60})
	if view := next.(model).View(); !strings.Contains(view, "\x1b[32mok\x1b[0m pkg") {
		t.Errorf("%q", view)
	}
}

func TestWindowTitle(t *testing.T) {
	m := newModel(Options{Out: &bytes.Buffer{}, SessionTitle: hostile})
	found := false
	var walk func(tea.Msg)
	walk = func(msg tea.Msg) {
		if b, ok := msg.(tea.BatchMsg); ok && len(b) > 0 && b[0] != nil {
			walk(b[0]())
			return
		}
		if s := fmt.Sprint(msg); strings.Contains(s, "52;c;eA==") {
			found = true
			if bad := drivesTerminal(s); bad != "" {
				t.Errorf("%s in the title %q", bad, s)
			}
		}
	}
	walk(m.Init()())
	if !found {
		t.Error("no window title was set")
	}
}
