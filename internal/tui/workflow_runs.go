package tui

// /workflows: the runs of workflow scripts (PRD-081), after Claude Code's
// progress view: a list of runs, a run's phases with their agents, and one
// agent with its prompt and result.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// actionWorkflow is runtime.ActionWorkflow.
const actionWorkflow = "workflow"

// runSheet is the open /workflows view.
type runSheet struct {
	cursor int
	run    string // the open run's shell; "" is the list
	loaded *client.Shell
	phase  string // the open phase, when inPhase
	inside bool
	agent  int // the open agent's ID, 0 for none
	scroll int
	err    string
}

// workflowStarted is the result row of a call that started a run.
const workflowStarted = "Running in the background (/workflows to watch)"

const noPhase = "Agents" // those that the script started before any phase()

// allRuns are the session's runs, the newest first.
func (m *model) allRuns() (out []client.Shell) {
	for _, s := range m.shells {
		if s.Workflow != nil {
			out = append(out, s)
		}
	}
	slices.Reverse(out)
	return out
}

func (m *model) runningRuns() (n int) {
	for _, s := range m.backgroundShells() {
		if s.Workflow != nil {
			n++
		}
	}
	return n
}

// runningCalls counts the calls to MCP servers in the background.
func (m *model) runningCalls() (n int) {
	for _, s := range m.backgroundShells() {
		if s.MCP {
			n++
		}
	}
	return n
}

// openRuns opens a run, the only one, or the list.
func (m *model) openRuns(id string) tea.Cmd {
	m.runs = &runSheet{}
	if all := m.allRuns(); id == "" && len(all) == 1 {
		id = all[0].ID
	}
	cmds := []tea.Cmd{m.pollShells(), m.scheduleShellPoll()}
	if id != "" {
		m.runs.run = id
		cmds = append(cmds, m.loadRun(id))
	}
	return tea.Batch(cmds...)
}

func (m *model) loadRun(id string) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s, err := c.GetShell(ctx, id)
		return shellDetailMsg{id: id, shell: s, err: err}
	}
}

func (r *runSheet) got(m *model, msg shellDetailMsg) {
	r.err = ""
	switch {
	case msg.err != nil:
		r.err = m.errText(msg.err, "")
	case msg.shell != nil && msg.shell.Workflow != nil:
		r.loaded = msg.shell
	}
}

// phaseCount is a phase with how many of its agents ended.
type phaseCount struct {
	title     string
	done, all int
}

// phasesOf are the phases of w: the declared ones, and those that its agents
// name beside them.
func phasesOf(w *client.WorkflowRun) (out []phaseCount) {
	at := map[string]int{}
	add := func(title string) int {
		i, ok := at[title]
		if !ok {
			i = len(out)
			at[title] = i
			out = append(out, phaseCount{title: title})
		}
		return i
	}
	for _, p := range w.Phases {
		add(p.Title)
	}
	for _, a := range w.Agents {
		i := add(agentPhase(a))
		out[i].all++
		if a.EndedAt != nil {
			out[i].done++
		}
	}
	return out
}

func agentPhase(a client.WorkflowAgent) string {
	if a.Phase == "" {
		return noPhase
	}
	return a.Phase
}

func agentsIn(w *client.WorkflowRun, phase string) (out []client.WorkflowAgent) {
	for _, a := range w.Agents {
		if agentPhase(a) == phase {
			out = append(out, a)
		}
	}
	return out
}

// runLine is a run in one line.
func runLine(s *client.Shell, now time.Time) string {
	w := s.Workflow
	end := now
	if s.EndedAt != nil {
		end = *s.EndedAt
	}
	done := 0
	for _, a := range w.Agents {
		if a.EndedAt != nil {
			done++
		}
	}
	line := fmt.Sprintf("%s · %s · %d/%s · %s", w.Name, runState(s.State), done, plural(len(w.Agents), "agent", "agents"),
		shortDuration(end.Sub(s.StartedAt).Round(time.Second)))
	if w.Tokens > 0 {
		line += " · " + humanTokens(w.Tokens) + " tokens"
	}
	if w.CostUSD > 0 {
		line += " · " + Dollars(w.CostUSD)
	}
	return line
}

// runState is the state in the words of the person: a shell is killed, a run
// is stopped.
func runState(s string) string {
	if s == "killed" {
		return "stopped"
	}
	return s
}

func (m *model) handleRunsKey(msg tea.KeyMsg) tea.Cmd {
	r := m.runs
	key := msg.String()
	n := 0
	var w *client.WorkflowRun
	switch {
	case r.run == "":
		n = len(m.allRuns())
	case r.loaded != nil:
		w = r.loaded.Workflow
		if n = len(phasesOf(w)); r.inside {
			n = len(agentsIn(w, r.phase))
		}
	}
	r.cursor = max(0, min(r.cursor, n-1))
	switch key {
	case "esc", "ctrl+c":
		m.runs = nil
	case "left":
		switch {
		case r.agent != 0:
			r.agent, r.scroll = 0, 0
		case r.inside:
			r.inside, r.cursor = false, max(0, slices.IndexFunc(phasesOf(w), func(p phaseCount) bool { return p.title == r.phase }))
		case r.run != "":
			at := r.run
			*r = runSheet{cursor: max(0, slices.IndexFunc(m.allRuns(), func(s client.Shell) bool { return s.ID == at }))}
		}
	case "up", "pgup", "down", "pgdown":
		step := 1
		if strings.HasPrefix(key, "pg") {
			step = 10
		}
		if key == "up" || key == "pgup" {
			step = -step
		}
		if r.agent != 0 || r.run != "" && n == 0 {
			r.scroll = max(0, r.scroll+step) // the view cuts what is too far
		} else {
			r.cursor = max(0, min(r.cursor+step, n-1))
		}
	case "enter", "right", " ":
		switch {
		case r.agent != 0 || n == 0:
		case r.run == "":
			id := m.allRuns()[r.cursor].ID
			*r = runSheet{run: id}
			return m.loadRun(id)
		case r.inside:
			r.agent, r.scroll = agentsIn(w, r.phase)[r.cursor].ID, 0
		default:
			r.phase, r.inside, r.cursor = phasesOf(w)[r.cursor].title, true, 0
		}
	case "x":
		return m.stopInRun(w)
	}
	return nil
}

// stopInRun stops the selected agent, or else the run.
func (m *model) stopInRun(w *client.WorkflowRun) tea.Cmd {
	r, c := m.runs, m.opts.Client
	if r.run == "" {
		if all := m.allRuns(); r.cursor < len(all) && all[r.cursor].State == "running" {
			return m.killShell(all[r.cursor].ID)
		}
		return nil
	}
	if w == nil || r.loaded.State != "running" || c == nil {
		return nil
	}
	if !r.inside {
		return m.killShell(r.run)
	}
	in := agentsIn(w, r.phase)
	i := r.cursor
	if r.agent != 0 {
		i = slices.IndexFunc(in, func(a client.WorkflowAgent) bool { return a.ID == r.agent })
	}
	if i < 0 || i >= len(in) || in[i].TaskID == "" || in[i].EndedAt != nil {
		return nil
	}
	task, run := in[i].TaskID, r.run
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := c.CancelTask(ctx, task); err != nil && !client.IsConflict(err) && !client.IsNotFound(err) {
			return shellDetailMsg{id: run, err: err}
		}
		s, err := c.GetShell(ctx, run)
		return shellDetailMsg{id: run, shell: s, err: err}
	}
}

func (m *model) renderRunsSheet(width int) string {
	r, st := m.runs, m.styles
	var out textBuilder
	out.WriteString(st.dim.Render(strings.Repeat("─", max(1, width))) + "\n")
	line := func(text string) { out.WriteString("  " + truncate(text, max(10, width-3)) + "\n") }
	row := func(i int, mark, text string) {
		text = truncate(text, max(10, width-8))
		if i == r.cursor {
			out.WriteString("  " + st.cyan.Render("❯") + " " + mark + " " + st.cyan.Render(text) + "\n")
			return
		}
		out.WriteString("    " + mark + " " + text + "\n")
	}
	room := max(5, m.height-14)
	// rows draws n rows, those around the cursor when they are too many.
	rows := func(n int, draw func(int)) {
		r.cursor = max(0, min(r.cursor, n-1))
		from := max(0, min(r.cursor-room/2, n-room))
		to := min(n, from+room)
		if from > 0 {
			line(st.dim.Render(fmt.Sprintf("  ↑ %d more", from)))
		}
		for i := from; i < to; i++ {
			draw(i)
		}
		if to < n {
			line(st.dim.Render(fmt.Sprintf("  ↓ %d more", n-to)))
		}
	}
	// box draws lines of text, those from r.scroll on.
	box := func(lines []string, room int) {
		r.scroll = max(0, min(r.scroll, len(lines)-room))
		to := min(len(lines), r.scroll+room)
		for _, l := range lines[r.scroll:to] {
			out.WriteString("  " + l + "\n")
		}
		if len(lines) > room {
			line(st.dim.Render(fmt.Sprintf("Lines %d to %d of %d", r.scroll+1, to, len(lines))))
		}
	}
	var hint string
	switch {
	case r.run == "":
		all := m.allRuns()
		out.WriteString("  " + st.bold.Render("Workflows") + "\n\n")
		if len(all) == 0 {
			line(st.dim.Render("None ran in this conversation yet. Ask for one, or type / and the name of a saved one."))
			hint = "esc to close"
			break
		}
		rows(len(all), func(i int) { row(i, runMark(st, all[i].State), shownText(runLine(&all[i], time.Now()))) })
		hint = "↑/↓ to select · enter to open · x to stop · esc to close"
	case r.loaded == nil:
		if r.err == "" {
			line(st.dim.Render("Loading…"))
		}
		hint = "← to go back · esc to close"
	default:
		s := r.loaded
		w := s.Workflow
		live := s.State == "running"
		out.WriteString("  " + runMark(st, s.State) + " " + truncate(shownText(runLine(s, time.Now())), max(10, width-5)) + "\n\n")
		if r.agent != 0 {
			i := slices.IndexFunc(w.Agents, func(a client.WorkflowAgent) bool { return a.ID == r.agent })
			if i < 0 {
				hint = "← to go back · esc to close"
				break
			}
			a := w.Agents[i]
			out.WriteString("  " + st.bold.Render(truncate(shownText(a.Label), max(10, width-4))) + "\n")
			line(st.dim.Render(agentFacts(a, time.Now())))
			out.WriteString("\n")
			box(slices.Concat([]string{st.bold.Render("Prompt")}, textLines(a.Prompt, width-4),
				[]string{"", st.bold.Render("Result")}, textLines(resultOf(a), width-4)), max(5, room-3))
			hint = "↑/↓ to scroll · ← to go back · esc to close"
			if live && a.EndedAt == nil && a.TaskID != "" {
				hint = "↑/↓ to scroll · x to stop it · ← to go back · esc to close"
			}
			break
		}
		if r.inside {
			in := agentsIn(w, r.phase)
			out.WriteString("  " + st.bold.Render(truncate(shownText(r.phase), max(10, width-4))) + "\n")
			rows(len(in), func(i int) {
				row(i, runMark(st, in[i].State), shownText(in[i].Label)+" · "+agentFacts(in[i], time.Now()))
			})
			hint = "↑/↓ to select · enter for its prompt and result · x to stop it · ← to go back · esc to close"
			if !live {
				hint = "↑/↓ to select · enter for its prompt and result · ← to go back · esc to close"
			}
			break
		}
		phases := phasesOf(w)
		rows(len(phases), func(i int) {
			p, state := phases[i], "queued"
			switch {
			case p.all > 0 && p.done == p.all:
				state = "completed"
			case p.all > 0 && live:
				state = "running"
			}
			row(i, runMark(st, state), fmt.Sprintf("%s  %d/%s", shownText(p.title), p.done, plural(p.all, "agent", "agents")))
		})
		if end := w.Result + w.Error; end != "" {
			title := "Result"
			if w.Error != "" {
				title = "It did not finish"
			}
			out.WriteString("\n  " + st.bold.Render(title) + "\n")
			lines := textLines(end, width-4)
			if most := max(4, room-len(phases)-3); len(lines) > most {
				left := len(lines) - most
				lines = append(lines[:most:most], st.dim.Render(fmt.Sprintf("… %s more; the conversation has all of it", plural(left, "line", "lines"))))
			}
			for _, l := range lines {
				out.WriteString("  " + l + "\n")
			}
		}
		hint = "↑/↓ to select · enter for its agents · ← for all runs · esc to close"
		if live {
			hint = "↑/↓ to select · enter for its agents · x to stop the run · ← for all runs · esc to close"
		}
	}
	if r.err != "" {
		out.WriteString("\n" + errorRows(st, r.err, width))
	}
	out.WriteString("\n")
	for _, l := range wrapText(hint, max(10, width-4)) {
		out.WriteString("  " + st.dim.Render(l) + "\n")
	}
	return out.String()
}

// textLines are the lines of a text, what is hidden in them written out.
func textLines(text string, width int) (out []string) {
	for l := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
		out = append(out, wrapText(shownText(l), max(10, width))...)
	}
	return out
}

// runNotice is the row for the end of a run.
func runNotice(s *client.Shell) core.Notice {
	n := core.Notice{Text: fmt.Sprintf("Workflow %q finished", s.Workflow.Name), State: "completed"}
	switch s.State {
	case "killed":
		n = core.Notice{Text: fmt.Sprintf("Workflow %q was stopped", s.Workflow.Name), State: "stopped"}
	case "failed":
		n = core.Notice{Text: fmt.Sprintf("Workflow %q did not finish: %s", s.Workflow.Name, s.Workflow.Error), State: "failed"}
	}
	n.Text += " · " + plural(len(s.Workflow.Agents), "agent", "agents")
	if s.EndedAt != nil {
		n.Text += " · " + shortDuration(s.EndedAt.Sub(s.StartedAt).Round(time.Second))
	}
	n.Text += " · /workflows shows it"
	return n
}

func resultOf(a client.WorkflowAgent) string {
	switch {
	case a.Result != "":
		return a.Result
	case a.State == "killed":
		return "It was stopped; the script got null."
	case a.EndedAt == nil:
		return "It is not there yet."
	}
	return "(empty)"
}

func agentFacts(a client.WorkflowAgent, now time.Time) string {
	parts := []string{runState(a.State)}
	if a.StartedAt != nil {
		if a.EndedAt != nil {
			now = *a.EndedAt
		}
		parts = append(parts, shortDuration(now.Sub(*a.StartedAt).Round(time.Second)))
	}
	if a.Tokens > 0 {
		parts = append(parts, humanTokens(a.Tokens)+" tokens")
	}
	return strings.Join(parts, " · ")
}

func runMark(st *styles, state string) string {
	switch state {
	case "running":
		return st.cyan.Render("●")
	case "completed":
		return st.green.Render("✔")
	case "failed":
		return st.red.Render("✗")
	case "killed":
		return st.yellow.Render("■")
	}
	return st.dim.Render("○")
}

// scriptWindow is the part of a workflow's question that fits, and says that
// there is more: the person decides about all of it.
func (s *questionSheet) scriptWindow(st *styles, text []string, room int) []string {
	room = max(4, room-1)
	s.page = room - 1
	s.scroll = max(0, min(s.scroll, len(text)-room))
	to := s.scroll + room
	note := fmt.Sprintf("Lines %d to %d of %d · ", s.scroll+1, to, len(text))
	if to < len(text) {
		note = "  " + st.yellow.Render(note+"pgdown to read on")
	} else {
		note = "  " + st.dim.Render(note+"the end · pgup to go back")
	}
	return append(slices.Clone(text[s.scroll:to]), note)
}
