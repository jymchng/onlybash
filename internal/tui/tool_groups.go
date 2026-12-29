package tui

// Consecutive tool calls fold into one row, as Claude Code's collapsed
// groups: when a second call follows the first with nothing between them
// (no text, prompt or agent row), both rows become
//
//	● Ran 3 shell commands · 1 failed (ctrl+o to expand)
//	  ⎿  Bash(sed -n '80,102p' src/agt/tui/app.py)
//
// naming what the group did and the latest call. The transcript view (ctrl+o)
// shows every call with its output. The group is a marker in
// the history drawn at view time, so it grows in place as calls arrive.

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// toolGroupAct is one call: its header row and, once it ended, its ⎿ block.
type toolGroupAct struct {
	_                      [0]func()
	name, command, preview string
	head, block            string
	failed, done           bool
	group                  string // the group it was folded into, if any
}

type toolGroup struct {
	acts []*toolGroupAct
	open bool // a click opened it
	rev  int  // counts the changes, for the render cache
}

// toolRun tracks the calls that can still fold together: the last
// standalone call and where its rows start, the open group, and the
// history length right after them (anything appended since breaks the run).
type toolRun struct {
	last      *toolGroupAct
	lastStart int
	group     string
	end       int
}

func toolGroupMarker(id string) string { return "\x00tools:" + id + "\x00" }

var toolGroupMarkerRE = lazyregexp.New("\x00tools:([^\x00]*)\x00")

// startToolRow adds a call's header to the transcript, folding it into the
// run of calls just before it.
func (m *model) startToolRow(callID, name, command, preview string) {
	act := &toolGroupAct{name: name, command: command, preview: preview, head: clipLine(linkedCall(&m.opts, name, preview))}
	if m.toolActsByCall == nil {
		m.toolActsByCall = map[string]*toolGroupAct{}
	}
	m.toolActsByCall[callID] = act
	r := &m.toolRun
	contiguous := len(m.history) == r.end && m.opts.ScreenReader == "" // printed lines do not fold
	switch {
	case contiguous && r.group != "" && m.toolGroups[r.group] != nil:
		g := m.toolGroups[r.group]
		act.group = r.group
		g.acts = append(g.acts, act)
		g.rev++
	case contiguous && r.last != nil && r.lastStart < len(m.history) && m.history[r.lastStart] == r.last.head:
		if m.toolGroups == nil {
			m.toolGroups = map[string]*toolGroup{}
		}
		m.toolGroupSeq++
		id := fmt.Sprint(m.toolGroupSeq)
		r.last.group, act.group = id, id
		m.toolGroups[id] = &toolGroup{acts: []*toolGroupAct{r.last, act}}
		m.history = append(m.history[:r.lastStart], toolGroupMarker(id))
		r.group, r.last = id, nil
	default:
		m.history = append(m.history, act.head)
		r.last, r.lastStart, r.group = act, len(m.history)-1, ""
	}
	r.end = len(m.history)
}

// endToolRow records a call's ⎿ block: inside its group, or under its
// standalone header (keeping the run open).
func (m *model) endToolRow(callID, block string, failed bool) {
	act := m.toolActsByCall[callID]
	if act == nil {
		if block != "" {
			m.history = append(m.history, block)
		}
		return
	}
	delete(m.toolActsByCall, callID)
	act.block, act.failed, act.done = block, failed, true
	if g := m.toolGroups[act.group]; g != nil {
		g.rev++
	}
	if act.group != "" || block == "" {
		return
	}
	contiguous := len(m.history) == m.toolRun.end
	m.history = append(m.history, block)
	if contiguous {
		m.toolRun.end = len(m.history)
	}
}

// expandToolGroups replaces group markers with their current rendering.
func (m *model) expandToolGroups(body string) string {
	if !strings.Contains(body, "\x00tools:") {
		return body
	}
	return toolGroupMarkerRE.ReplaceAllStringFunc(body, func(s string) string {
		if g := m.toolGroups[toolGroupMarkerRE.FindStringSubmatch(s)[1]]; g != nil {
			return m.renderToolGroup(g)
		}
		return ""
	})
}

func (m *model) renderToolGroup(g *toolGroup) string {
	if m.expandTools {
		var b textBuilder
		for _, a := range g.acts {
			b.WriteString(a.head)
			b.WriteString(a.block)
		}
		return b.String()
	}
	st := m.styles
	acts := make([]toolAct, 0, len(g.acts))
	for _, a := range g.acts {
		acts = append(acts, toolAct{Name: a.name, Command: a.command, Failed: a.failed})
	}
	summary := capitalize(TurnSummary(acts))
	hint := i18n.T(" (ctrl+o to expand)")
	if g.open {
		hint = i18n.T(" (click to close)")
	}
	head := st.accent.Render("● ") + summary + st.dim.Render(hint) + "\n"
	if st.plain {
		head = "● " + summary + hint + "\n"
	}
	if g.open {
		var b textBuilder
		b.WriteString(head)
		for _, a := range g.acts {
			b.WriteString(a.head + a.block)
		}
		return b.String()
	}
	last := g.acts[len(g.acts)-1]
	call := toolDisplayName(last.name)
	if last.preview != "" {
		call += "(" + previewOneLine(last.preview) + ")"
	}
	return head + clipLine("  "+dimPaths(st, "⎿  "+truncate(call, previewCells))) + "\n"
}

// capitalize upper-cases the first letter ("ran 3 …" → "Ran 3 …").
func capitalize(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// groupSaysAll reports whether the turn ends in a group row with all its
// calls: "Thought for …" right below it would only say the same again.
func (m *model) groupSaysAll() bool {
	g := m.toolGroups[m.toolRun.group]
	return g != nil && len(m.history) == m.toolRun.end && len(g.acts) == len(m.toolActs)
}

// scriptPurpose is what the model says that a command of several lines does.
//
//go:noinline
func scriptPurpose(data map[string]any) string {
	about, _ := decodeArgsMap(data["arguments"])["description"].(string)
	if about = previewOneLine(about); about == "" {
		return ""
	}
	return " … · " + about
}
