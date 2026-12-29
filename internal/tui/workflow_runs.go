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
	"github.com/jymchng/onlybash/internal/i18n"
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
	calls  runCalls // of the open agent
	filter string   // the state of the agents that are shown, "" for all
	save   *runSave
	note   string // what became of the last key
	failed string // why it did nothing
	err    string
}

// runSave is the question where to keep a run's script.
type runSave struct {
	project bool
	exists  bool // another workflow is in the file: enter replaces it
}

// runNoteMsg is what became of p, r or s; run is to be shown now, if any.
type runNoteMsg struct {
	note   string
	run    string
	exists bool
	saved  bool // there is a new /NAME
	err    error
}

// workflowStarted is the result row of a call that started a run.
const workflowStarted = "Running in the background (/workflows to watch)"

const noPhase = "Agents" // those that the script started before any phase()

// allRuns are the session's runs, the newest first.
func (m *model) allRuns() (out []client.Shell) {
	for _, s := range m.shells {
		if s.Workflow != nil && s.Workflow.ResumedAs == "" { // the run that went on stands for it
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

// largeRun: the server calls one of the running workflows large.
func (m *model) largeRun() bool {
	return slices.ContainsFunc(m.backgroundShells(), func(s client.Shell) bool { return s.Workflow != nil && s.Workflow.Large })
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
		if agentDone(w, a) {
			out[i].done++
		}
	}
	return out
}

// agentDone: one that ended with a run that was stopped is not done.
func agentDone(w *client.WorkflowRun, a client.WorkflowAgent) bool {
	return a.EndedAt != nil && (w.Error == "" || a.State != "killed")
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

// shownAgents are the agents of the open phase that the filter leaves.
func (r *runSheet) shownAgents(w *client.WorkflowRun) []client.WorkflowAgent {
	in := agentsIn(w, r.phase)
	if r.filter == "" {
		return in
	}
	return slices.DeleteFunc(in, func(a client.WorkflowAgent) bool { return a.State != r.filter })
}

// nextFilter goes to the next state that an agent of the phase has.
func (r *runSheet) nextFilter(w *client.WorkflowRun) {
	states := []string{"", "running", "queued", "completed", "failed", "killed"}
	at := slices.Index(states, r.filter)
	for _, s := range states[at+1:] {
		if slices.ContainsFunc(agentsIn(w, r.phase), func(a client.WorkflowAgent) bool { return a.State == s }) {
			r.filter, r.cursor = s, 0
			return
		}
	}
	r.filter, r.cursor = "", 0
}

// runLine is a run in one line.
func runLine(s *client.Shell, now time.Time) string {
	w := s.Workflow
	done := 0
	for _, a := range w.Agents {
		if agentDone(w, a) {
			done++
		}
	}
	state := runState(s.State)
	if w.Paused {
		state = stateWord("paused")
	}
	line := fmt.Sprintf("%s · %s · %d/%s · %s", w.Name, state, done, i18n.N(len(w.Agents), "%d agent", "%d agents"),
		shortDuration(s.Ran(now).Round(time.Second)))
	if w.Tokens > 0 {
		line += " · " + i18n.F("%s tokens", humanTokens(w.Tokens))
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
		s = "stopped"
	}
	return stateWord(s)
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
			n = len(r.shownAgents(w))
		}
	}
	r.cursor = max(0, min(r.cursor, n-1))
	r.note, r.failed = "", ""
	if r.save != nil {
		return m.handleRunSaveKey(key, w)
	}
	if r.agent != 0 { // as in Claude Code
		switch key {
		case "j":
			key = "down"
		case "k":
			key = "up"
		}
	}
	switch key {
	case "esc", "ctrl+c":
		m.runs = nil
	case "left":
		switch {
		case r.agent != 0:
			r.agent, r.scroll = 0, 0
		case r.inside:
			r.filter = ""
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
		case r.agent != 0:
			if key != "right" {
				r.calls.whole, r.scroll = !r.calls.whole, 0
			}
		case n == 0:
		case r.run == "":
			id := m.allRuns()[r.cursor].ID
			*r = runSheet{run: id}
			return m.loadRun(id)
		case r.inside:
			r.openAgent(r.shownAgents(w)[r.cursor])
			return m.loadCalls()
		default:
			r.phase, r.inside, r.cursor = phasesOf(w)[r.cursor].title, true, 0
		}
	case "x":
		return m.stopInRun(w)
	case "f":
		if r.inside && r.agent == 0 {
			r.nextFilter(w)
		}
	case "p":
		if w != nil {
			return m.pauseOrResume(r.loaded)
		}
	case "r":
		if a := r.selected(w); a != nil && a.State == "running" {
			id, n := r.run, a.ID
			return m.onRun(func(ctx context.Context, c *client.Client) runNoteMsg {
				return runNoteMsg{run: id, note: i18n.T("It begins again."), err: c.RestartRunAgent(ctx, id, n)}
			})
		}
	case "s":
		if w != nil && w.SaveTo != nil {
			r.save = &runSave{project: w.SaveTo.Project != ""}
		}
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
	a := r.selected(w)
	if a == nil || a.TaskID == "" || a.EndedAt != nil {
		return nil
	}
	task, run := a.TaskID, r.run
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

// selected is the open agent, or the one under the cursor.
func (r *runSheet) selected(w *client.WorkflowRun) *client.WorkflowAgent {
	if w == nil || !r.inside {
		return nil
	}
	in := r.shownAgents(w)
	i := r.cursor
	if r.agent != 0 {
		in = w.Agents
		i = slices.IndexFunc(in, func(a client.WorkflowAgent) bool { return a.ID == r.agent })
	}
	if i < 0 || i >= len(in) {
		return nil
	}
	return &in[i]
}

// onRun asks the daemon for something about a run.
func (m *model) onRun(do func(context.Context, *client.Client) runNoteMsg) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return do(ctx, c)
	}
}

func (m *model) pauseOrResume(s *client.Shell) tea.Cmd {
	id := s.ID
	switch {
	case s.State == "running":
		return m.onRun(func(ctx context.Context, c *client.Client) runNoteMsg {
			return runNoteMsg{run: id, note: i18n.T("Paused. p goes on; finished agents keep their answers."), err: c.PauseRun(ctx, id)}
		})
	case s.Workflow.Resumable:
		return m.onRun(func(ctx context.Context, c *client.Client) runNoteMsg {
			next, err := c.ResumeRun(ctx, id)
			if err != nil {
				return runNoteMsg{run: id, err: err}
			}
			return runNoteMsg{run: next.ID, note: i18n.T("It goes on.")}
		})
	}
	return nil
}

// ranOnRun shows what became of p, r or s.
func (m *model) ranOnRun(msg runNoteMsg) tea.Cmd {
	r := m.runs
	var cmds []tea.Cmd
	if msg.saved && msg.err == nil {
		cmds = append(cmds, m.loadSkills(false))
	}
	if r == nil {
		return tea.Batch(cmds...)
	}
	r.note = msg.note
	switch {
	case msg.exists:
		r.note = ""
		if r.save != nil {
			r.save.exists = true
		}
	case msg.err != nil:
		r.note, r.failed = "", m.errText(msg.err, "")
	default:
		r.save = nil
	}
	cmds = append(cmds, m.pollShells(), m.scheduleShellPoll())
	if msg.run != "" && r.run != "" {
		r.run = msg.run
		cmds = append(cmds, m.loadRun(msg.run))
	}
	return tea.Batch(cmds...)
}

// handleRunSaveKey is a key while the question where to save is open.
func (m *model) handleRunSaveKey(key string, w *client.WorkflowRun) tea.Cmd {
	r := m.runs
	switch key {
	case "esc", "ctrl+c", "left":
		r.save = nil
	case "tab", "up", "down":
		if w.SaveTo.Project != "" && w.SaveTo.User != "" {
			r.save.project, r.save.exists = !r.save.project, false
		}
	case "enter":
		id, project, replace, name := r.run, r.save.project, r.save.exists, w.Name
		return m.onRun(func(ctx context.Context, c *client.Client) runNoteMsg {
			path, exists, err := c.SaveRun(ctx, id, project, replace)
			return runNoteMsg{run: id, exists: exists, saved: !exists, err: err, note: i18n.F("Saved as %s. /%s starts it.", path, name)}
		})
	}
	return nil
}

// runSaveLines is that question.
func runSaveLines(st *styles, s *runSave, w *client.WorkflowRun, width int) (out []string) {
	out = append(out, st.bold.Render(i18n.F("Save as /%s", shownText(w.Name))))
	for _, p := range []struct {
		project    bool
		path, what string
	}{{true, w.SaveTo.Project, i18n.T("this project, for everyone who clones it")}, {false, w.SaveTo.User, i18n.T("only you, in every project")}} {
		if p.path == "" {
			continue
		}
		mark, show := "  ", func(s string) string { return s }
		if p.project == s.project {
			mark, show = st.cyan.Render("❯")+" ", func(s string) string { return st.cyan.Render(s) }
		}
		at := 0
		if !p.project && w.SaveTo.Project != "" {
			at = 1
		}
		hit := st.hit(hitEnter, at, p.project == s.project)
		for i, l := range wrapText(shownText(p.path), max(10, width-6)) {
			if i > 0 {
				mark = "  "
			}
			out = append(out, hit+mark+show(l))
		}
		out = append(out, hit+"  "+st.dim.Render(p.what))
	}
	if s.exists {
		out = append(out, "", st.yellow.Render(i18n.T("Another workflow is in that file. Enter replaces it.")))
	}
	return out
}

func (m *model) renderRunsSheet(width int) string {
	r, st := m.runs, m.styles
	var out textBuilder
	out.WriteString(st.dim.Render(strings.Repeat("─", max(1, width))) + "\n")
	line := func(text string) { out.WriteString("  " + truncate(text, max(10, width-3)) + "\n") }
	row := func(i int, mark, text string) {
		text = truncate(text, max(10, width-8))
		out.WriteString(st.hit(hitEnter, i, i == r.cursor))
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
			line(st.dim.Render(i18n.F("  ↑ %d more", from)))
		}
		for i := from; i < to; i++ {
			draw(i)
		}
		if to < n {
			line(st.dim.Render(i18n.F("  ↓ %d more", n-to)))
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
			line(st.dim.Render(i18n.F("Lines %d to %d of %d", r.scroll+1, to, len(lines))))
		}
	}
	var hint string
	switch {
	case r.run == "":
		all := m.allRuns()
		out.WriteString("  " + st.bold.Render(i18n.T("Workflows")) + "\n\n")
		if len(all) == 0 {
			line(st.dim.Render(i18n.T("None ran in this conversation yet. Ask for one, or type / and the name of a saved one.")))
			hint = i18n.T("esc to close")
			break
		}
		rows(len(all), func(i int) { row(i, runMark(st, all[i].State), shownText(runLine(&all[i], time.Now()))) })
		hint = i18n.T("↑/↓ to select · enter to open · x to stop · esc to close")
	case r.loaded == nil:
		if r.err == "" {
			line(st.dim.Render(i18n.T("Loading…")))
		}
		hint = i18n.T("← to go back · esc to close")
	default:
		s := r.loaded
		w := s.Workflow
		live := s.State == "running"
		out.WriteString("  " + runMark(st, s.State) + " " + truncate(shownText(runLine(s, time.Now())), max(10, width-5)) + "\n\n")
		if r.save != nil && w.SaveTo != nil {
			for _, l := range runSaveLines(st, r.save, w, width) {
				out.WriteString("  " + l + "\n")
			}
			hint = i18n.T("tab to switch · enter to save · esc to go back")
			break
		}
		if r.agent != 0 {
			i := slices.IndexFunc(w.Agents, func(a client.WorkflowAgent) bool { return a.ID == r.agent })
			if i < 0 {
				hint = i18n.T("← to go back · esc to close")
				break
			}
			a := w.Agents[i]
			out.WriteString("  " + st.bold.Render(truncate(shownText(agentName(a)), max(10, width-4))) + "\n")
			line(st.dim.Render(agentFacts(a, time.Now())))
			out.WriteString("\n")
			box(r.calls.agentLines(st, a, live && a.EndedAt == nil, width-4), max(5, room-3))
			switch works := live && a.EndedAt == nil && a.TaskID != ""; {
			case works && r.calls.whole:
				hint = i18n.T("↑/↓ to scroll · enter to see less · x to stop it · r to start it again · ← to go back · esc to close")
			case works:
				hint = i18n.T("↑/↓ to scroll · enter to see all · x to stop it · r to start it again · ← to go back · esc to close")
			case r.calls.whole:
				hint = i18n.T("↑/↓ to scroll · enter to see less · ← to go back · esc to close")
			default:
				hint = i18n.T("↑/↓ to scroll · enter to see all · ← to go back · esc to close")
			}
			break
		}
		if r.inside {
			in := r.shownAgents(w)
			title := phaseName(r.phase)
			if r.filter != "" {
				title += i18n.F(" · only %s", runState(r.filter))
			}
			out.WriteString("  " + st.bold.Render(truncate(title, max(10, width-4))) + "\n")
			rows(len(in), func(i int) {
				row(i, runMark(st, in[i].State), shownText(agentName(in[i]))+" · "+agentFacts(in[i], time.Now()))
			})
			hint = i18n.T("↑/↓ to select · enter for its prompt and result · x to stop it · r to start it again · f to filter · ← to go back · esc to close")
			if !live {
				hint = i18n.T("↑/↓ to select · enter for its prompt and result · f to filter · ← to go back · esc to close")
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
			case p.all > 0:
				state = "killed"
			}
			row(i, runMark(st, state), fmt.Sprintf("%s  %d/%s", phaseName(p.title), p.done, i18n.N(p.all, "%d agent", "%d agents")))
		})
		if end := w.Result + w.Error; end != "" {
			title := i18n.T("Result")
			switch {
			case w.Paused:
				title = i18n.T("Paused")
			case w.Error != "":
				title = i18n.T("It did not finish")
			}
			out.WriteString("\n  " + st.bold.Render(title) + "\n")
			lines := textLines(end, width-4)
			if most := max(4, room-len(phases)-3); len(lines) > most {
				left := len(lines) - most
				lines = append(lines[:most:most], st.dim.Render(i18n.N(left, "… %d more line; the conversation has all of it", "… %d more lines; the conversation has all of it")))
			}
			for _, l := range lines {
				out.WriteString("  " + l + "\n")
			}
		}
		hint = i18n.T("↑/↓ to select · enter for its agents")
		switch {
		case live:
			hint += i18n.T(" · p to pause · x to stop the run")
		case w.Resumable:
			hint += i18n.T(" · p to go on")
		}
		if w.SaveTo != nil && w.SaveTo.Project+w.SaveTo.User != "" {
			hint += i18n.T(" · s to save its script")
		}
		hint += i18n.T(" · ← for all runs · esc to close")
	}
	if r.note != "" {
		out.WriteString("\n")
		for _, l := range textLines(r.note, width-4) {
			out.WriteString("  " + st.green.Render(l) + "\n")
		}
	}
	for _, err := range []string{r.failed, r.err} {
		if err != "" {
			out.WriteString("\n" + errorRows(st, err, width))
		}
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
	n := core.Notice{Text: i18n.F("Workflow %q finished", s.Workflow.Name), State: "completed"}
	switch s.State {
	case "killed":
		if s.Workflow.Paused {
			return core.Notice{Text: i18n.F("Workflow %q is paused · p in /workflows goes on", s.Workflow.Name), State: "stopped"}
		}
		n = core.Notice{Text: i18n.F("Workflow %q was stopped", s.Workflow.Name), State: "stopped"}
	case "failed":
		n = core.Notice{Text: i18n.F("Workflow %q did not finish: %s", s.Workflow.Name, s.Workflow.Error), State: "failed"}
	}
	n.Text += " · " + i18n.N(len(s.Workflow.Agents), "%d agent", "%d agents")
	bad := 0
	for _, a := range s.Workflow.Agents {
		if a.State == "failed" {
			bad++
		}
	}
	if bad > 0 {
		n.Text += i18n.F(", %d failed", bad)
		if s.State == "completed" {
			n.State = "failed"
		}
	}
	if s.EndedAt != nil {
		n.Text += " · " + shortDuration(s.Ran(*s.EndedAt).Round(time.Second))
	}
	n.Text += i18n.T(" · /workflows shows it")
	return n
}

// phaseName is a phase as the sheet shows it: only the name of the agents
// before the first phase is the program's own.
func phaseName(title string) string {
	if title == noPhase {
		return i18n.T("Agents")
	}
	return shownText(title)
}

func resultOf(a client.WorkflowAgent) string {
	switch {
	case a.Result != "":
		return a.Result
	case a.State == "killed":
		return i18n.T("It was stopped; the script got null.")
	case a.EndedAt == nil:
		return i18n.T("It is not there yet.")
	}
	return "(empty)"
}

// agentName is the label, and how often the agent began again.
func agentName(a client.WorkflowAgent) string {
	if a.Tries > 1 {
		return i18n.F("%s (retry %d)", a.Label, a.Tries-1)
	}
	return a.Label
}

func agentFacts(a client.WorkflowAgent, now time.Time) string {
	parts := []string{runState(a.State)}
	if a.Saved {
		return parts[0] + i18n.T(" · kept from before")
	}
	if a.StartedAt != nil {
		parts = append(parts, shortDuration(a.Ran(now).Round(time.Second)))
	}
	if a.Tokens > 0 {
		parts = append(parts, i18n.F("%s tokens", humanTokens(a.Tokens)))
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

// scriptWindow is the part of a question that fits, and says that
// there is more: the person decides about all of it.
func (s *questionSheet) scriptWindow(st *styles, text []string, room int) []string {
	room = max(4, room-1)
	s.page = room - 1
	s.scroll = max(0, min(s.scroll, len(text)-room))
	to := s.scroll + room
	say := s.tongue()
	note := say.sayf(i18n.Mark("Lines %d to %d of %d · "), s.scroll+1, to, len(text))
	if to < len(text) {
		note = "  " + st.yellow.Render(note+say.say(i18n.Mark("pgdown to read on")))
	} else {
		note = "  " + st.dim.Render(note+say.say(i18n.Mark("the end · pgup to go back")))
	}
	return append(slices.Clone(text[s.scroll:to]), note)
}
