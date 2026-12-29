package tui

// Tool rows follow Claude Code's rendering (research/claude-code-agent-ux/
// screenshots/cc-41..43): a ● header clipped to the window with "…", a ⎿
// block with the command's real output, "(No output)", or "Error: Exit
// code N" with stderr in red, and a turn summary with verbs ("listed 1
// directory, ran 3 shell commands · 1 failed").
//
// Agent rows are event-driven: the session emits subagent.started,
// subagent.progress and subagent.finished on the parent's stream, each
// carrying the spawning tool_call_id, and the row is drawn from that state
// at view time, so it changes in place as events arrive.
//
// A row that is a preview (a call, an agent's activity) is one line cut at
// the window's edge; output and errors wrap (reflow.go).

import (
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
)

// toolAct is one tool call of the current turn, for the summary line.
type toolAct struct {
	Name    string
	Command string
	Failed  bool
	// The person said no, so it did not run.
	Declined bool
	// The lines it adds and removes, for the focus view.
	Added, Removed int
}

// TurnSummary describes what a turn's tool calls did, Claude Code style:
// "read 2 files, ran 3 shell commands · 1 failed · 1 declined". Empty when
// there was no call.
func TurnSummary(acts []toolAct) string {
	var read, listed, wrote, edited, ran, agents, other, failed, declined int
	for _, a := range acts {
		if a.Declined {
			declined++
			continue
		}
		if a.Failed {
			failed++
		}
		switch strings.ToLower(a.Name) {
		case "read", "read_file", "view", "view_image", "cat":
			read++
		case "write", "write_file":
			wrote++
		case "edit", "str_replace":
			edited++
		case "task", "delegate":
			agents++
		case "bash", "shell", "exec", "command", "run":
			if isListing(a.Command) {
				listed++
			} else {
				ran++
			}
		default:
			other++
		}
	}
	var parts []string
	add := func(n int, said string) {
		if n > 0 {
			parts = append(parts, said)
		}
	}
	add(read, i18n.N(read, "read %d file", "read %d files"))
	add(listed, i18n.N(listed, "listed %d directory", "listed %d directories"))
	add(wrote, i18n.N(wrote, "wrote %d file", "wrote %d files"))
	add(edited, i18n.N(edited, "edited %d file", "edited %d files"))
	add(ran, i18n.N(ran, "ran %d shell command", "ran %d shell commands"))
	add(agents, i18n.N(agents, "ran %d agent", "ran %d agents"))
	add(other, i18n.N(other, "used %d tool", "used %d tools"))
	s := strings.Join(parts, ", ")
	if failed > 0 && s != "" {
		s += i18n.F(" · %d failed", failed)
	}
	if declined > 0 {
		if s != "" {
			s += " · "
		}
		s += i18n.F("%d declined", declined)
	}
	return s
}

// listingWords start a command that only lists files.
var listingWords = map[string]bool{"ls": true, "find": true, "tree": true, "fd": true}

var stepRE = lazyregexp.New(`&&|;|\|\|`)

// isListing reports whether a shell command lists directories: its first
// real step (after pwd / cd) is ls, find, tree or fd.
func isListing(cmd string) bool {
	for _, step := range stepRE.Split(cmd, -1) {
		fields := strings.Fields(step)
		if len(fields) == 0 || fields[0] == "pwd" || fields[0] == "cd" {
			continue
		}
		return listingWords[fields[0]]
	}
	return false
}

// ToolSummary is TurnSummary for callers that only know tool names.
func ToolSummary(_ int, tools []string) string {
	acts := make([]toolAct, len(tools))
	for i, t := range tools {
		acts[i] = toolAct{Name: t}
	}
	return TurnSummary(acts)
}

// anyStrings reads a []any of strings from an event payload.
//
//go:noinline
func anyStrings(v any) []string {
	if ss, ok := v.([]string); ok {
		return ss
	}
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// What the daemon answers for work that goes on.
const (
	agentStarted = "Backgrounded agent (↓ to manage · ctrl+x a to view)"
	shellStarted = "Running in the background (↓ to manage)"
)

// daemonSaid is a summary of the daemon's own in the language of the screen.
// All others are what a command printed.
func daemonSaid(summary string) string {
	switch summary {
	case "(No output)":
		return i18n.T("(No output)")
	case agentStarted:
		return i18n.T("Backgrounded agent (↓ to manage · ctrl+x a to view)")
	case shellStarted:
		return i18n.T("Running in the background (↓ to manage)")
	case workflowStarted:
		return i18n.T("Running in the background (/workflows to watch)")
	case runtime.StoppedSummary:
		return i18n.T("Interrupted · What should OnlyBash do instead?")
	case runtime.DeclinedSummary:
		return i18n.T("Declined")
	}
	return summary
}

// RenderToolBlock renders a tool's ⎿ block: the summary line, then detail
// lines (dim), error lines (red) and a "… +N lines" tail.
func RenderToolBlock(o *Options, summary string, detail, errs []string, more int, failed bool) string {
	st := stylesFor(o)
	var b textBuilder
	summary = daemonSaid(summary)
	head := st.dim.Render(summary)
	if failed {
		head = st.red.Render(summary)
	}
	if o.Plain {
		head = summary
	}
	if failed && o.ScreenReader != "" {
		head = i18n.T("tool error: ") + head
	}
	b.WriteString("  " + st.dim.Render("⎿ ") + " " + head + "\n")
	for _, d := range detail {
		b.WriteString("     " + st.dim.Render(d) + "\n")
	}
	for _, e := range errs {
		b.WriteString("     " + st.red.Render(e) + "\n")
	}
	if more > 0 {
		b.WriteString("     " + st.dim.Render(i18n.N(more, "… +%d line", "… +%d lines")) + "\n")
	}
	return b.String()
}

// agentRow is the live state of one ● Agent(...) row.
type agentRow struct {
	CallID      string
	Turn        string // the task that called it
	Description string
	ChildTaskID string
	Background  bool
	Started     time.Time
	ToolUses    int
	Tokens      int64
	Activity    []string // most recent last
	Ended       bool     // the parent's tool call returned
	Summary     string   // the tool.end summary
	Finished    bool     // subagent.finished arrived
	State       core.TaskState
	Error       string
	Elapsed     time.Duration
	rev         int // counts the changes, for the render cache
}

// agentRowMarker stands in the history for a row drawn at view time.
func agentRowMarker(callID string) string { return "\x00agent:" + callID + "\x00" }

var agentMarkerRE = lazyregexp.New("\x00agent:([^\x00]*)\x00")

// expandAgentRows replaces row markers with the rows' current rendering.
func (m *model) expandAgentRows(body string) string {
	if !strings.Contains(body, "\x00agent:") {
		return body
	}
	return agentMarkerRE.ReplaceAllStringFunc(body, func(s string) string {
		id := agentMarkerRE.FindStringSubmatch(s)[1]
		if r := m.agentRows[id]; r != nil {
			return m.renderAgentRow(r)
		}
		return ""
	})
}

// maxRowActivity is how many recent tool calls a running row lists.
const maxRowActivity = 3

// renderAgentRow draws ● Agent(desc) and its ⎿ state.
func (m *model) renderAgentRow(r *agentRow) string {
	st := m.styles
	desc := truncate(previewOneLine(r.Description), previewCells)
	head := clipLine(RenderTool(&m.opts, "task", desc))
	dimLine := func(prefix, s string) string {
		return clipLine(prefix+st.dim.Render(truncate(s, previewCells))) + "\n"
	}
	first := "  " + st.dim.Render("⎿ ") + " "
	switch {
	case r.Finished && (r.State == core.TaskFailed || r.Error != ""):
		msg := firstNonEmptyStr(r.Error, i18n.T("failed"))
		return head + first + st.red.Render(truncate(i18n.T("Error: ")+msg, previewCells)) + "\n"
	case r.Finished && r.State == core.TaskCancelled:
		return head + first + st.yellow.Render(i18n.T("Stopped")) + "\n"
	case r.Background:
		return head + dimLine(first, daemonSaid(firstNonEmptyStr(r.Summary, agentStarted)))
	case r.Finished || (r.Ended && !strings.HasPrefix(r.Summary, "Error")):
		elapsed := r.Elapsed
		if elapsed == 0 && !r.Started.IsZero() {
			elapsed = time.Since(r.Started)
		}
		stats := []string{i18n.N(r.ToolUses, "%d tool use", "%d tool uses")}
		if r.Tokens > 0 {
			stats = append(stats, i18n.F("%s tokens", humanTokens(r.Tokens)))
		}
		stats = append(stats, shortDuration(elapsed))
		return head + dimLine(first, i18n.F("Done (%s)", strings.Join(stats, " · ")))
	case r.Ended:
		return head + first + st.red.Render(truncate(r.Summary, previewCells)) + "\n"
	case len(r.Activity) == 0:
		return head + dimLine(first, i18n.T("Initializing…"))
	}
	var b textBuilder
	b.WriteString(head)
	for i, a := range r.Activity {
		prefix := "     "
		if i == 0 {
			prefix = first
		}
		b.WriteString(dimLine(prefix, a))
	}
	if hidden := r.ToolUses - len(r.Activity); hidden > 0 {
		b.WriteString(dimLine("     ", i18n.N(hidden, "+%d more tool use", "+%d more tool uses")))
	}
	return b.String()
}

// rowForEvent finds the row a subagent.* event belongs to: by the spawning
// call's id, else by child task, else the newest unlinked row with the same
// description.
func (m *model) rowForEvent(ev *core.Event) *agentRow {
	if id, _ := ev.Data["tool_call_id"].(string); id != "" {
		if r := m.agentRows[id]; r != nil {
			return r
		}
	}
	child, _ := ev.Data["child_task_id"].(string)
	desc, _ := ev.Data["description"].(string)
	var match *agentRow
	for _, r := range m.agentRows {
		if child != "" && r.ChildTaskID == child {
			return r
		}
		if r.ChildTaskID == "" && desc != "" && r.Description == desc && (match == nil || r.Started.After(match.Started)) {
			match = r
		}
	}
	return match
}

// applyAgentRowEvent folds a subagent.* event into its row.
func (m *model) applyAgentRowEvent(ev *core.Event) {
	r := m.rowForEvent(ev)
	if r == nil {
		return
	}
	r.rev++
	if child, _ := ev.Data["child_task_id"].(string); child != "" {
		r.ChildTaskID = child
	}
	if bg, ok := ev.Data["background"].(bool); ok {
		r.Background = bg
	}
	if n, ok := ev.Data["tool_uses"].(float64); ok && int(n) >= r.ToolUses {
		r.ToolUses = int(n)
	}
	if n, ok := ev.Data["tokens"].(float64); ok && int64(n) > r.Tokens {
		r.Tokens = int64(n)
	}
	switch ev.Type {
	case "subagent.progress":
		tool, _ := ev.Data["tool"].(string)
		command, _ := ev.Data["command"].(string)
		label := toolDisplayName(tool)
		if c := previewOneLine(command); c != "" {
			label += "(" + c + ")"
		}
		r.Activity = append(r.Activity, label)
		if len(r.Activity) > maxRowActivity {
			r.Activity = r.Activity[len(r.Activity)-maxRowActivity:]
		}
	case "subagent.finished":
		r.Finished = true
		r.State = core.TaskCompleted
		if s, _ := ev.Data["state"].(string); s != "" {
			r.State = core.TaskState(s)
		}
		r.Error, _ = ev.Data["error"].(string)
		if ms, ok := ev.Data["elapsed_ms"].(float64); ok {
			r.Elapsed = time.Duration(ms) * time.Millisecond
		}
	}
}
