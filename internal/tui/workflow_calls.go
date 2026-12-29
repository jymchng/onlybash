package tui

// The tool calls of a workflow's agent, in its detail in /workflows, as Claude
// Code shows them: the latest with their state, and with enter each with what
// it was given and the start of what came back.

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

const (
	callsShown  = 8  // of the latest, until enter shows the detail whole
	briefPrompt = 6  // lines of the prompt until then
	briefResult = 10 // and of the result
	callStart   = 3  // lines of what a call brought
	callsKept   = 200
)

// runCalls are the calls of the agent that is open.
type runCalls struct {
	task  string // whose they are
	seq   int64  // the last event that was read
	list  []runCall
	left  int // older ones that are not kept
	todos []todoItem
	whole bool // enter was pressed
}

type runCall struct {
	id, title string
	state     string // of runMark
	result    []string
}

// runCallsMsg are the events of the agent's task since the last ones.
type runCallsMsg struct {
	task   string
	events []*core.Event
}

// openAgent opens the detail of an agent.
func (r *runSheet) openAgent(a client.WorkflowAgent) {
	r.agent, r.scroll, r.calls = a.ID, 0, runCalls{}
}

// loadCalls reads what the open agent did since the last time.
func (m *model) loadCalls() tea.Cmd {
	r, c := m.runs, m.opts.Client
	if c == nil || r == nil || r.agent == 0 || r.loaded == nil {
		return nil
	}
	task := ""
	for _, a := range r.loaded.Workflow.Agents {
		if a.ID == r.agent {
			task = a.TaskID
		}
	}
	if task == "" {
		return nil
	}
	if r.calls.task != task { // it began again, too
		r.calls = runCalls{task: task, whole: r.calls.whole}
	}
	after := r.calls.seq
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		events, err := c.Events(ctx, task, after)
		if err != nil {
			return nil // the next look has them; the run itself says what is wrong
		}
		return runCallsMsg{task, events}
	}
}

// add takes the events in. Two looks at the same time can bring one twice.
func (l *runCalls) add(msg runCallsMsg) {
	if msg.task != l.task {
		return
	}
	for _, ev := range msg.events {
		if ev.Seq <= l.seq {
			continue
		}
		l.seq = ev.Seq
		id := str(ev.Data["tool_call_id"])
		switch ev.Type {
		case "todo.updated":
			l.todos = todosIn(ev)
		case "tool.start":
			name := str(ev.Data["tool"])
			if name == "todo_write" {
				continue // the list stands for it
			}
			l.list = append(l.list, runCall{id: id, title: strings.TrimSpace(name + " " + toolPreviewN(name, ev.Data, 1000)), state: "running"})
			if n := len(l.list) - callsKept; n > 0 {
				l.list, l.left = append([]runCall(nil), l.list[n:]...), l.left+n
			}
		case "tool.end":
			for i := len(l.list) - 1; i >= 0; i-- {
				if c := &l.list[i]; c.id == id && c.state == "running" {
					summary := str(ev.Data["summary"])
					failed, _ := ev.Data["is_error"].(bool)
					if c.state = "completed"; failed || strings.HasPrefix(summary, "Error") {
						c.state = "failed"
					}
					detail := append(anyStrings(ev.Data["preview"]), anyStrings(ev.Data["output"])...)
					detail = append(detail, anyStrings(ev.Data["stderr"])...)
					if summary != "" {
						detail = append([]string{summary}, detail...)
					}
					c.result = append([]string(nil), detail[:min(len(detail), callStart)]...)
					break
				}
			}
		}
	}
}

// brief cuts lines to most of them, and says how many are left out.
func brief(st *styles, lines []string, most int) []string {
	if left := len(lines) - most; left > 0 {
		return append(lines[:most:most], st.dim.Render(i18n.N(left, "… %d more line", "… %d more lines")))
	}
	return lines
}

// agentLines is the detail of an agent. live: its run still goes on.
func (l *runCalls) agentLines(st *styles, a client.WorkflowAgent, live bool, width int) (out []string) {
	head := func(title string) {
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, st.bold.Render(title))
	}
	prompt, result := textLines(a.Prompt, width), textLines(resultOf(a), width)
	calls := l.list
	if !l.whole {
		prompt, result = brief(st, prompt, briefPrompt), brief(st, result, briefResult)
		calls = calls[max(0, len(calls)-callsShown):]
	}
	head(i18n.T("Prompt"))
	out = append(out, prompt...)
	if len(l.todos) > 0 {
		head(i18n.T("Its list"))
		for _, t := range l.todos {
			glyph, label := todoGlyph(t)
			out = append(out, truncate(glyph+" "+shownText(label), width))
		}
	}
	if len(calls) > 0 {
		head(i18n.T("Tool calls"))
		if n := l.left + len(l.list) - len(calls); n > 0 {
			out = append(out, st.dim.Render(i18n.N(n, "%d earlier call", "%d earlier calls")))
		}
		for _, c := range calls {
			state := c.state
			if state == "running" && !live {
				state = "killed" // it ended with its agent
			}
			mark := runMark(st, state) + " "
			if !l.whole {
				line := truncate(shownText(previewOneLine(c.title)), max(8, width-2))
				if state == "failed" && len(c.result) > 0 {
					line = truncate(shownText(previewOneLine(c.title+" · "+c.result[0])), max(8, width-2))
				}
				out = append(out, mark+line)
				continue
			}
			for i, t := range textLines(c.title, width-2) {
				if i > 0 {
					mark = "  "
				}
				out = append(out, mark+t)
			}
			for _, r := range c.result {
				out = append(out, st.dim.Render("  ⎿ "+truncate(shownText(previewOneLine(r)), max(8, width-4))))
			}
		}
	}
	head(i18n.T("Result"))
	return append(out, result...)
}
