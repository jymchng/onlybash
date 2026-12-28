package tui

// What the screen must be whatever stands on it (card #480): no more rows
// than the window has, no row wider than it, and nothing in it that acts on
// the terminal.

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// ours are the sequences that OnlyBash writes itself: a link of its own and
// the switch for rows whose width terminals see differently.
var ours = regexp.MustCompile("\x1b\\]8;;(https://[!-~]*)?\x1b\\\\|\x1b\\[\\?7[lh]")

// unsound is what is wrong with a screen of width by height, or "".
func unsound(screen string, width, height int) string {
	rows := strings.Split(screen, "\n") // an empty one after the last newline counts, as bubbletea counts it
	if len(rows) > height {
		return fmt.Sprintf("%d rows in a window of %d", len(rows), height)
	}
	for i, row := range rows {
		loose := strings.HasPrefix(row, "\x1b[?7l")
		row = ours.ReplaceAllString(row, "")
		if bad := drivesTerminal(row); bad != "" {
			return fmt.Sprintf("row %d: %s in %q", i, bad, row)
		}
		if strings.Contains(row, "\t") {
			return fmt.Sprintf("row %d: a tab, which has no width of its own, in %q", i, row)
		}
		if w := ansi.StringWidth(row); w > width && !loose {
			return fmt.Sprintf("row %d has %d cells of %d: %q", i, w, width, row)
		}
	}
	return ""
}

// strangeTexts are what a command, a model or a name on disk can hold.
var strangeTexts = map[string]string{
	"sequences":   hostile,
	"tabs":        "zqx\tone\ttwo\tthree\tfour\tfive\tsix\tseven\teight\tnine\tten\televen\ttwelve\tend",
	"one word":    "zqx" + strings.Repeat("abcdefghij", 60),
	"many lines":  "zqx" + strings.Repeat("\nline", 80),
	"returns":     "zqx 10%\rzqx 20%\rzqx 30%\r\nzqx done\r\n",
	"east asian":  "zqx" + strings.Repeat("漢字とかな한글", 30),
	"hebrew":      "zqx " + strings.Repeat("שלום עולם ", 30),
	"arabic":      "zqx " + strings.Repeat("مرحبا بالعالم ", 30),
	"joined":      "zqx " + strings.Repeat("👩‍👩‍👧‍👦 🏳️‍🌈 👍🏽 ❤️ 1️⃣ ", 20),
	"combining":   "zqx " + strings.Repeat("e"+strings.Repeat("\u0301", 40)+" ", 30),
	"flags":       "zqx " + strings.Repeat("🇩🇪🇫🇷", 30),
	"broken":      "zqx " + strings.Repeat("\xff\xfe\xc3(\xe2\x82 \xf0\x9f\x92 ", 20),
	"half a code": "zqx \x1b[31",
	"half a text": "zqx \x1b]0;title without an end",
	"no width":    "zqx" + strings.Repeat("\u200b\u200e\u2060\ufeff", 50) + "end",
	"nul":         "zqx\x00tools:1\x00\x00agent:1\x00\x1c\x1d\x1e\x1f\x1a",
}

func stressEvent(m *model, typ string, data map[string]any) {
	m.running = true
	next, _ := m.handleEvent(&core.Event{Type: typ, Data: data})
	*m = *next
}

// strangePlaces put a text wherever one from outside can stand.
var strangePlaces = map[string]func(m *model, s string){
	"folder, model and title": func(m *model, s string) {
		m.opts.Workspace, m.opts.Model, m.opts.SessionTitle = "/src/"+s, s, s
		m.history, m.rc = []string{headerMarker}, &renderCache{}
	},
	"answer": func(m *model, s string) {
		m.running = true
		m.finishTurn(nil, &client.TaskResult{Output: s}, nil)
	},
	"list, table and code in an answer": func(m *model, s string) {
		m.running = true
		one := strings.ReplaceAll(s, "\n", " ")
		m.finishTurn(nil, &client.TaskResult{Output: "# " + one + "\n\n* " + one + "\n  1. " + one + "\n\n> " + one + "\n\n| a | b |\n|---|---|\n| " + one + " | " + one + " |\n\n```go\n" + s + "\n```\n"}, nil)
	},
	"streamed answer": func(m *model, s string) { m.running = true; m.addAnswer(strings.ToValidUTF8(s, "\uFFFD")) },
	"error":           func(m *model, s string) { m.finishTurn(nil, nil, errors.New(s)) },
	"prompt":          func(m *model, s string) { m.history = append(m.history, RenderUserTurn(&m.opts, s)) },
	"typed":           func(m *model, s string) { *m = pasteOf(*m, s) },
	"queued":          func(m *model, s string) { m.running = true; *m = pasteOf(*m, s); *m = keyOf(*m, tea.KeyEnter) },
	"shell output": func(m *model, s string) {
		m.history = append(m.history, RenderShellCommand(&m.opts, s), RenderShellOutput(&m.opts, shellDoneMsg{stdout: s, stderr: s}, m.width))
	},
	"live output": func(m *model, s string) {
		stressEvent(m, "tool.start", map[string]any{"tool": "bash", "tool_call_id": "c1", "command": s})
		stressEvent(m, "tool.output", map[string]any{"tool_call_id": "c1", "tail": s})
	},
	"a call and its output": func(m *model, s string) {
		stressEvent(m, "tool.start", map[string]any{"tool": "bash", "tool_call_id": "c1", "command": s})
		stressEvent(m, "tool.end", map[string]any{"tool": "bash", "tool_call_id": "c1", "summary": s, "output": []any{s}, "stderr": []any{s}, "more": 3.0})
	},
	"calls in a group": func(m *model, s string) {
		for i := range 3 {
			id := fmt.Sprint("c", i)
			stressEvent(m, "tool.start", map[string]any{"tool": "mcp__" + s, "tool_call_id": id, "command": s, "arguments": "{}"})
			stressEvent(m, "tool.end", map[string]any{"tool_call_id": id, "summary": s, "output": []any{s}})
		}
	},
	"an agent's row": func(m *model, s string) {
		stressEvent(m, "tool.start", map[string]any{"tool": "task", "tool_call_id": "c1", "command": s})
		stressEvent(m, "subagent.started", map[string]any{"tool_call_id": "c1", "task_id": "t1", "agent": s, "description": s})
		stressEvent(m, "subagent.progress", map[string]any{"tool_call_id": "c1", "task_id": "t1", "tool": "bash", "command": s})
	},
	"agent panel": func(m *model, s string) { m.subagents = []subagentEntry{running("t1", s, s), running("t2", s, s)} },
	"todo": func(m *model, s string) {
		m.running, m.todos = true, []todoItem{{Content: s, Status: "in_progress"}, {Content: s, Status: "pending"}}
	},
	"status line": func(m *model, s string) { m.statusText = s },
	"toast":       func(m *model, s string) { m.toast, m.toastUntil = s, time.Now().Add(time.Minute) },
	"question":    func(m *model, s string) { askHostile(m, s) },
	"agents hub": func(m *model, s string) {
		m.overlay = &overlayState{loaded: true, sessions: []hubSession{{SessionID: "ses_1", Title: s, Name: s, Directory: s, Brief: s, Host: s, Started: time.Now()}, {SessionID: "ses_2", Name: s, Brief: s}}}
	},
	"search": func(m *model, s string) {
		m.history = append(m.history, RenderAssistant(&m.opts, s, flowWidth))
		*m = keyOf(*m, tea.KeyCtrlF)
		*m = pasteOf(*m, "zqx")
	},
}

func pasteOf(m model, s string) model {
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true})
	return next.(model)
}

func keyOf(m model, k tea.KeyType) model {
	next, _ := m.Update(tea.KeyMsg{Type: k})
	return next.(model)
}

// TestSmallWindowKeepsThePrompt: in a window of a few rows the line that is
// typed stays, and a click goes to the row it is on.
func TestSmallWindowKeepsThePrompt(t *testing.T) {
	u := newMouser(t, 20)
	u.send(tea.WindowSizeMsg{Width: 20, Height: 5})
	u.m.running, u.m.verb, u.m.tip = true, "Thinking", "A tip that takes several rows here"
	u.m.todos = []todoItem{{Content: "one", Status: "pending"}, {Content: "two", Status: "pending"}}
	u.m = pasteOf(u.m, "hello there")
	view := u.m.View()
	if !strings.Contains(view, "hello") {
		t.Fatalf("the prompt is not on the screen:\n%s", view)
	}
	x, y := u.at("hello")
	u.click(x+2, y)
	if at := u.m.input.Position(); at != 2 {
		t.Errorf("a click on the third letter put the cursor at %d", at)
	}
	askHostile(&u.m, "rm -r build")
	u.m.input.SetValue("")
	if view = u.m.View(); !strings.Contains(view, "❯") {
		t.Errorf("no cursor in the question:\n%s", view)
	}
}

// TestStrangeTextEverywhere: each text at each place, in windows from 20 by 5.
func TestStrangeTextEverywhere(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for place, put := range strangePlaces {
		for name, text := range strangeTexts {
			for _, size := range [][2]int{{120, 40}, {60, 20}, {20, 5}} {
				w, h := size[0], size[1]
				t.Run(fmt.Sprintf("%s/%s/%dx%d", place, name, w, h), func(t *testing.T) {
					m := newModel(Options{Workspace: "/src/web", Model: "m1"})
					m.styles, m.plain = newStyles(false), false
					m = update(t, m, tea.WindowSizeMsg{Width: w, Height: h})
					put(&m, text)
					if bad := unsound(m.View(), w, h); bad != "" {
						t.Error(bad)
					}
					m = update(t, m, tea.WindowSizeMsg{Width: w + 13, Height: h + 3})
					if bad := unsound(m.View(), w+13, h+3); bad != "" {
						t.Errorf("after a resize: %s", bad)
					}
				})
			}
		}
	}
}
