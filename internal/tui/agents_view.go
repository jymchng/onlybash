package tui

// The in-place agent view: a subagent or session transcript shown instead of
// the main conversation.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Agent view

// agentView holds the transcript shown while viewing an agent.
type agentView struct {
	entries []map[string]any
	err     error
	loading bool
	// replay draws the session with the main conversation's renderer
	// (agents_replay.go); entries are the fallback when it has no tasks.
	replay *agentReplay
	// pending are prompts posted to this agent's running turn that it has
	// not read yet (POST /v1/sessions/{id}/messages). They draw under the
	// conversation with the same "Queued · ctrl+x ctrl+s to send now" block
	// main shows, until the child's user.message event marks them read.
	pending []postedMsg
	// rendered caches the entries' render for the width it was drawn at
	// (PRD-049): a redraw with the same entries and width reuses it.
	rendered      string
	renderedFor   []map[string]any
	renderedWidth int
	renders       int // how many times the entries were rendered (tests)
}

// transcriptBody renders the entries, reusing the last render when neither
// the entries nor the width changed.
func (v *agentView) transcriptBody(o *Options, st *styles, width int) string {
	same := len(v.renderedFor) == len(v.entries) && v.renderedWidth == width &&
		(len(v.entries) == 0 || &v.renderedFor[0] == &v.entries[0])
	if !same || v.renders == 0 {
		v.rendered = renderTranscriptEntries(o, st, v.entries, width)
		v.renderedFor, v.renderedWidth = v.entries, width
		v.renders++
	}
	return v.rendered
}

// agentViewMsg carries a fetched transcript.
type agentViewMsg struct {
	key     string
	entries []map[string]any
	err     error
	// resumed is a follow-up task of a hub-opened session (not a subagent
	// row, so no snapshot reports it) that had ended when the transcript
	// was read; done carries its final state.
	resumed string
	done    *core.Task
	// tasks are the session's tasks with their new events, for the replay.
	tasks []replayTask
	// session and goal: the session's stored /goal, read with it.
	session  string
	goal     *core.SessionGoal
	goalRead bool
}

// loadView fetches the viewed agent's session transcript.
func (m *model) loadView() tea.Cmd {
	c := m.opts.Client
	e := m.viewedEntry()
	if c == nil || e == nil {
		return nil
	}
	key, sessionID, taskID := m.viewKey, e.SessionID, e.TaskID
	resumed := ""
	if m.findEntry(m.viewKey) < 0 {
		resumed = e.Resumed
	}
	var cur replayCursor
	if m.view != nil && m.view.replay != nil {
		cur = m.view.replay.cursor()
	} else {
		cur = (*agentReplay)(nil).cursor()
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		// Read the follow-up's state first, so what is read next holds the
		// whole reply once it has ended.
		var done *core.Task
		if resumed != "" {
			if t, err := c.GetTask(ctx, resumed); err == nil && t.State.Terminal() {
				done = t
			}
		}
		if sessionID == "" && taskID != "" {
			if t, err := c.GetTask(ctx, taskID); err == nil {
				sessionID = t.SessionID
			}
		}
		if sessionID == "" {
			return agentViewMsg{key: key} // not started yet
		}
		var goal *core.SessionGoal
		goalRead := false
		if s, err := c.GetSession(ctx, sessionID); err == nil {
			goal, goalRead = s.Goal, true
		}
		// The session's recorded events, replayed through the main
		// conversation's renderer.
		if tasks, err := loadReplayTasks(ctx, c, sessionID, cur); err == nil && len(tasks) > 0 {
			return agentViewMsg{key: key, resumed: resumed, done: done, tasks: tasks,
				session: sessionID, goal: goal, goalRead: goalRead}
		}
		// No tasks (a session made another way): its transcript.
		tr, err := c.Transcript(ctx, sessionID)
		if taskID == "" && client.IsNotFound(err) {
			return agentViewMsg{key: key}
		}
		if err != nil {
			return agentViewMsg{key: key, err: err}
		}
		raw, _ := tr["entries"].([]any)
		entries := make([]map[string]any, 0, len(raw))
		for _, v := range raw {
			if mm, ok := v.(map[string]any); ok {
				entries = append(entries, mm)
			}
		}
		return agentViewMsg{key: key, entries: entries, resumed: resumed, done: done}
	}
}

// agentViewSpaced is agentViewBody with blocks spaced as spaceBlocks lays
// them out, as the body area draws it. The replay's history comes spaced
// from its render cache, so only the seams and the short live tail are
// spaced here: the agent view takes one separator pass, like main
// (PRD-006).
func (m *model) agentViewSpaced(width int) string {
	e := m.viewedEntry()
	if e == nil {
		return ""
	}
	v := m.view
	if v == nil || v.replay == nil || len(v.replay.order) == 0 {
		return spaceBlocks(m.agentViewBody(width))
	}
	rv := v.replay.view(m)
	hist, _ := rv.cachedHistoryBody()
	tail := rv.appendTail(hist)[len(hist):] + m.viewTail()
	return spaceJoin(spaceJoin(m.agentViewOrigin(*e), hist), spaceBlocks(tail))
}

// agentViewLines is agentViewSpaced as display lines, from the replay's line
// cache. ok is false when there is no replay to draw or its layout needs the
// joined text.
func (m *model) agentViewLines() (lines []string, ok bool) {
	e, v := m.viewedEntry(), m.view
	if e == nil || v == nil || v.replay == nil || len(v.replay.order) == 0 {
		return nil, false
	}
	rv := v.replay.view(m)
	rv.lead = strings.TrimSuffix(m.agentViewOrigin(*e), "\n")
	flat, endsNL, ok := rv.historyFlatLines()
	if !ok {
		return nil, false
	}
	return rv.withTail(flat, endsNL, true, m.viewTail()), true
}

// viewTail is what follows the viewed conversation: the prompts it has not
// read and the notes of commands run here.
func (m *model) viewTail() string {
	return m.renderAgentPending() + layoutText(m.viewNoteText(), m.flowCells())
}

// agentViewOrigin is the agent view's first line: where the conversation
// came from.
func (m *model) agentViewOrigin(e subagentEntry) string {
	origin := i18n.T("› From main")
	if e.Model != "" {
		origin += " · " + termtext.Printable(e.Model)
	}
	if e.TaskID == "" {
		origin = i18n.F("› Session %s", e.SessionID)
	}
	return clipTo(m.styles.dim.Render(origin), m.contentWidth()) + "\n"
}

// agentViewBody renders the viewed agent's conversation for the body area,
// before block spacing (agentViewSpaced).
func (m *model) agentViewBody(width int) string {
	st := m.styles
	e := m.viewedEntry()
	if e == nil {
		return ""
	}
	var b textBuilder
	b.WriteString(m.agentViewOrigin(*e))
	v := m.view
	if v != nil && v.replay != nil && len(v.replay.order) > 0 {
		// The main conversation's own renderer, fed the agent's events.
		rv := v.replay.view(m)
		b.WriteString(rv.conversationBody())
		// Prompts posted to the child's turn and not yet read draw under it,
		// exactly as main draws its queue.
		b.WriteString(m.viewTail())
		return b.String()
	}
	switch {
	case v == nil || (v.loading && len(v.entries) == 0 && v.err == nil):
		b.WriteString(st.dim.Render(i18n.T("  Loading transcript…")) + "\n")
	case v.err != nil && len(v.entries) == 0:
		b.WriteString(errorRows(st, "✗ "+i18n.T("Could not read this conversation. ")+m.errText(v.err, ""), width) +
			st.dim.Render(i18n.T("  It is read again until it works · esc to leave")) + "\n")
	}
	if v != nil {
		b.WriteString(v.transcriptBody(&m.opts, st, flowWidth))
	}
	if e.live() {
		glyph := m.spinnerGlyph()
		meta := shortDuration(e.elapsed(time.Now()))
		if e.Tokens > 0 {
			meta += " · ↓ " + i18n.F("%s tokens", humanTokens(e.Tokens))
		}
		b.WriteString("\n" + st.accent.Render(glyph) + st.dim.Render(i18n.F(" Working… (%s)", meta)) + "\n")
		if e.Activity != "" {
			b.WriteString(st.dim.Render("  ⎿  "+e.Activity) + "\n")
		}
	} else if e.State == core.TaskFailed {
		reason := previewOneLine(e.Error)
		if reason == "" {
			reason = i18n.F("no reason recorded (onlybash logs %s)", firstNonEmptyStr(e.SessionID, e.TaskID))
		}
		b.WriteString("\n" + st.red.Render("✗ "+i18n.T("Failed: ")+reason) + "\n")
	} else if e.State == core.TaskCancelled {
		b.WriteString("\n" + st.yellow.Render("■ "+i18n.T("Stopped")) + "\n")
	}
	b.WriteString(m.viewNoteText())
	return layoutText(b.String(), width)
}

// renderTranscriptEntries renders session transcript entries exactly as the
// main conversation draws them live: ❯ prompt, ● Tool(args) for each call
// with its ⎿ result block beneath, ● answer text.
func renderTranscriptEntries(o *Options, _ *styles, entries []map[string]any, width int) string {
	p := transcriptPart{entries: entries}
	results := map[string]map[string]any{}
	p.addResults(results)
	return p.render(o, results, width)
}

// transcriptPart is a stretch of a transcript, drawn as it looks in the
// whole. A tool result is drawn under its call, which may be in the part
// before.
type transcriptPart struct {
	entries []map[string]any
	done    map[string]bool   // results drawn under a call before the part
	names   map[string]string // names of the calls without an id before it
	// Set by render.
	calls   map[string]string // tool call id → tool name
	orphans map[string]bool   // results drawn without a call before them
	open    map[string]bool   // calls drawn without a result
}

// addResults adds the part's tool results by call id. The newest result of
// an id counts, so parts are added from the newest to the oldest.
//
//go:noinline
func (p *transcriptPart) addResults(results map[string]map[string]any) {
	for i := len(p.entries) - 1; i >= 0; i-- {
		en := p.entries[i]
		if role, _ := en["role"].(string); role == "tool" {
			if id, _ := en["tool_call_id"].(string); id != "" && results[id] == nil {
				results[id] = en
			}
		}
	}
}

// follow tells the part about the calls of a part before it and the results
// known since, and reports whether it must be drawn again.
func (p *transcriptPart) follow(calls map[string]string, results map[string]map[string]any) bool {
	changed := false
	for id := range p.open {
		changed = changed || results[id] != nil
	}
	for id := range p.orphans {
		name, ok := calls[id]
		if !ok {
			continue
		}
		changed = true
		if id == "" {
			p.names = map[string]string{"": name}
			continue
		}
		if p.done == nil {
			p.done = map[string]bool{}
		}
		p.done[id] = true
	}
	return changed
}

// render draws the part. results holds every known result by call id.
func (p *transcriptPart) render(o *Options, results map[string]map[string]any, width int) string {
	var b textBuilder
	p.calls, p.orphans, p.open = map[string]string{}, map[string]bool{}, map[string]bool{}
	names, done := map[string]string{}, map[string]bool{}
	maps.Copy(names, p.names)
	maps.Copy(done, p.done)
	room := min(width-6, previewCells)
	head := func(line string) string { return line }
	if width == flowWidth {
		head = clipLine // the window cuts it
	}
	writeResult := func(en map[string]any, name string) {
		content, _ := en["content"].(string)
		summary, detail, errs, more, failed := transcriptToolResult(name, content)
		comment, declined := transcriptComment(content)
		if declined {
			summary = "Declined"
		}
		if summary != "" {
			b.WriteString(cutBlock(o, str(en["tool_call_id"]), RenderToolBlock(o, fitWidth(summary, room), fitLines(detail, room), fitLines(errs, room), more, failed), more))
		}
		if comment != "" {
			b.WriteString(commentLine(o, comment))
		}
		b.WriteString(changesBlock(o, en["changes"], changedShown, width))
	}
	for i, en := range p.entries {
		if i > 0 && p.entries[i-1]["stopped"] == true {
			b.WriteString(stoppedMark(o))
		}
		role, _ := en["role"].(string)
		content, _ := en["content"].(string)
		switch role {
		case "system":
			continue
		case "user":
			if strings.TrimSpace(content) != "" {
				shown := shownOf(en)
				for _, n := range shown.Notices {
					b.WriteString(noticeRow(o, n))
				}
				if s := renderShellTurn(o, shown.Text, width); s != "" {
					b.WriteString(s)
				} else if shown.Text != "" {
					b.WriteString(RenderUserTurn(o, wrapPrompt(shown.Text, width)))
				}
				b.WriteString(promptFiles(o, shown.Files, width))
			}
		case "tool":
			id, _ := en["tool_call_id"].(string)
			if done[id] {
				continue // drawn under its call
			}
			name, _ := en["name"].(string)
			if name == "" {
				var known bool
				if name, known = names[id]; !known {
					p.orphans[id] = true
				}
			}
			if id != "" {
				p.orphans[id] = true
			}
			if name == "todo_write" {
				continue
			}
			writeResult(en, name)
		default:
			if n, _ := en["notice"].(string); n != "" {
				b.WriteString(stylesFor(o).yellow.Render(wrapPrompt(noticeMark+stripANSI(n), width)) + "\n")
			}
			if strings.TrimSpace(content) != "" {
				b.WriteString(RenderAssistant(o, content, width) + "\n")
			}
			calls, _ := en["tool_calls"].([]any)
			for _, c := range calls {
				call, _ := c.(map[string]any)
				name, _ := call["name"].(string)
				id, _ := call["id"].(string)
				raw, _ := call["arguments"].(string)
				names[id], p.calls[id] = name, name
				if name == "todo_write" {
					done[id] = id != "" // the list stands for it, as live
					continue
				}
				avail := width - len(toolDisplayName(name)) - 5
				b.WriteString(head(linkedCall(o, name, toolPreviewN(name, argsPreviewData(name, raw), min(max(10, avail), previewCells)))))
				// Its result right beneath, as the live view draws it.
				if r, ok := results[id]; ok && id != "" {
					writeResult(r, name)
					done[id] = true
				} else if id != "" {
					p.open[id] = true
				}
			}
		}
	}
	if n := len(p.entries); n > 0 && p.entries[n-1]["stopped"] == true {
		b.WriteString(stoppedMark(o))
	}
	return b.String()
}

// stoppedMark stands where the person stopped a turn.
func stoppedMark(o *Options) string {
	return stylesFor(o).yellow.Render("■ "+i18n.T("Interrupted · What should OnlyBash do instead?")) + "\n\n"
}

// argsPreviewData shapes a call's raw arguments like a tool.start event's
// data, so toolPreviewN draws the same header.
func argsPreviewData(name, raw string) map[string]any {
	data := map[string]any{"arguments": raw}
	var args map[string]any
	if json.Unmarshal([]byte(raw), &args) != nil {
		return data
	}
	for k, v := range args {
		data[k] = v
	}
	switch {
	case name == "skill":
		data["command"], _ = args["name"].(string)
	case strings.HasPrefix(name, "mcp__"):
		keys := make([]string, 0, len(args))
		for k := range args {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, fmt.Sprintf("%s: %v", k, args[k]))
		}
		data["command"] = strings.Join(parts, ", ")
	}
	return data
}

// transcriptToolResult summarises a stored tool result as the live ⎿ block:
// the runtime's summary words, output lines, stderr in red.
func transcriptToolResult(name, content string) (summary string, detail, errs []string, more int, failed bool) {
	var obj map[string]any
	if json.Unmarshal([]byte(content), &obj) != nil {
		return previewOneLine(strings.TrimSpace(content)), nil, nil, 0, false
	}
	if obj["unsandboxed"] == true {
		defer func() { summary = outsideNote(true, "") + " · " + summary }()
	}
	msg, _ := obj["error"].(string)
	stopped := strings.HasPrefix(msg, "command interrupted") && str(obj["stdout"])+str(obj["stderr"]) != ""
	if msg != "" && !stopped {
		return "Error: " + previewOneLine(msg), nil, nil, 0, true
	}
	lines := func(s string) []string {
		s = strings.TrimRight(s, "\n")
		if s == "" {
			return nil
		}
		return strings.Split(s, "\n")
	}
	clip := func(ls []string) ([]string, int) {
		if len(ls) > 3 {
			return ls[:3], len(ls) - 3
		}
		return ls, 0
	}
	switch strings.ToLower(name) {
	case "workflow":
		if _, ok := obj["shell_id"]; ok {
			return workflowStarted, nil, nil, 0, false
		}
	case "bash":
		if _, ok := obj["shell_id"]; ok {
			return shellStarted, nil, nil, 0, false
		}
		out, errOut := lines(str(obj["stdout"])), lines(str(obj["stderr"]))
		code, _ := obj["exit_code"].(float64)
		if code != 0 && !stopped {
			e, n := clip(append(out, errOut...))
			return fmt.Sprintf("Error: Exit code %d", int(code)), nil, e, n, true
		}
		if len(out) == 0 && len(errOut) == 0 {
			return "(No output)", nil, nil, 0, false
		}
		all := append(out, errOut...)
		d, n := clip(all[1:])
		return all[0], d, nil, n, false
	case "read", "view_image":
		if img, ok := obj["image"].(string); ok {
			return "Viewed image " + str(obj["path"]) + " (" + img + ")", nil, nil, 0, false
		}
		if part, ok := obj["shown"].(string); ok {
			return "Read " + str(obj["path"]) + " (" + part + ")", nil, nil, 0, false
		}
		if n, ok := obj["lines"].(float64); ok {
			return fmt.Sprintf("Read %d %s", int(n), pluralWord(int(n), "line", "lines")), nil, nil, 0, false
		}
	case "write":
		if n, ok := obj["lines"].(float64); ok {
			return fmt.Sprintf("Wrote %d %s to %s", int(n), pluralWord(int(n), "line", "lines"), str(obj["path"])), nil, nil, 0, false
		}
	case "edit":
		return "Updated " + str(obj["path"]), nil, nil, 0, false
	case "agent", "task", "delegate":
		if obj["status"] == "dispatched" {
			return agentStarted, nil, nil, 0, false
		}
	case "killshell", "kill_shell":
		if s := str(obj["message"]); s != "" {
			return previewOneLine(s), nil, nil, 0, false
		}
	case "skill":
		if f := str(obj["file"]); f != "" {
			return "Read " + f, nil, nil, 0, false
		}
		if str(obj["instructions"]) != "" {
			return "Successfully loaded skill", nil, nil, 0, false
		}
	}
	return previewOneLine(toolContentPreview(content)), nil, nil, 0, false
}

func str(v any) string { s, _ := v.(string); return s }

//go:noinline
func pluralWord(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func fitLines(ls []string, w int) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = fitWidth(l, w)
	}
	return out
}

// toolContentPreview pulls a readable line out of a JSON tool result.
func toolContentPreview(s string) string {
	var obj map[string]any
	if json.Unmarshal([]byte(s), &obj) == nil {
		for _, k := range []string{"summary", "error", "answer", "stdout", "content", "status"} {
			if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		if t, ok := obj["task"].(map[string]any); ok {
			return runtime.TaskSummary(str(t["id"]), str(t["subject"]), str(t["status"]), str(t["owner"]))
		}
	}
	return strings.TrimSpace(s)
}

// PlainTranscript renders transcript entries as the conversation shows them,
// without colour: what `onlybash logs <session>` prints.
func PlainTranscript(entries []map[string]any, width int) string {
	return renderTranscriptEntries(&Options{}, newStyles(true), entries, width)
}

// viewReply is sessionReply on the screen of an agent.
func (m *model) viewReply(command, text string, failed bool) {
	at := len(m.history)
	m.sessionReply(command, text, failed)
	said := strings.Join(m.history[at:], "")
	m.history = m.history[:at]
	m.goalViewNote(said)
}

// inMain runs f for the terminal's own conversation while an agent is on the
// screen: what waited in its queue was typed there.
func (m *model) inMain(f func() tea.Cmd) tea.Cmd {
	key, entry := m.viewKey, m.viewEntry
	m.viewKey, m.viewEntry = "", nil
	cmd := f()
	if m.viewKey == "" {
		m.viewKey, m.viewEntry = key, entry
	}
	return cmd
}
