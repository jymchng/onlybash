package tui

// The /hooks panel (PRD-058), on the /mcp panel's model: a list of the
// settings files with hooks, and on Enter one file's hooks in full (whole
// commands, pinned scripts, what changed) with Approve and Deny. Its
// content comes from the daemon; the decision is made here, about exactly
// the content shown, so the API needs no way to approve.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/startedby"
	"github.com/jymchng/onlybash/internal/termtext"
)

type hooksSheet struct {
	loading bool
	err     string
	list    *client.HookList
	cursor  int
	page    *hooks.Source // the open file; a snapshot, so a reload cannot swap it
	action  int
	scroll  int
}

// hooksLoadedMsg carries GET /v1/hooks.
type hooksLoadedMsg struct {
	list    *client.HookList
	err     error
	startup bool // the start-up check: only hooks that wait are mentioned
}

func (m *model) loadHooks(startup bool) tea.Cmd {
	c, dir := m.opts.Client, projectDir(&m.opts)
	if c == nil || (startup && (m.opts.Bare || m.opts.SafeMode)) {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		list, err := c.ListHooks(ctx, dir)
		return hooksLoadedMsg{list: list, err: err, startup: startup}
	}
}

func (m *model) openHooksSheet() tea.Cmd {
	m.hooksPanel = &hooksSheet{loading: true}
	m.menuOpen, m.mentionOpen = false, false
	return m.loadHooks(false)
}

func (m *model) applyHooks(msg hooksLoadedMsg) {
	if msg.startup {
		if msg.err == nil {
			if n := hooksNotice(msg.list); n != "" {
				m.history = append(m.history, m.styles.dim.Render("  "+n)+"\n\n")
			}
		}
		return
	}
	p := m.hooksPanel
	if p == nil {
		return
	}
	p.loading, p.err = false, ""
	if msg.err != nil {
		p.err = m.errText(msg.err, "")
		return
	}
	p.list = msg.list
	p.list.AddFlag()
	p.cursor = min(p.cursor, max(0, len(p.list.Sources)-1))
}

// hooksNotice is the start-up line for hooks that wait for a decision.
func hooksNotice(list *client.HookList) string {
	project, user := 0, 0
	for _, s := range list.Sources {
		if !s.Pending() {
			continue
		}
		if s.Scope == "user" {
			user += s.PendingHooks()
		} else {
			project += s.PendingHooks()
		}
	}
	var parts []string
	if project > 0 {
		parts = append(parts, i18n.N(project, "%d project hook needs approval", "%d project hooks need approval"))
	}
	if user > 0 {
		parts = append(parts, i18n.N(user, "%d user hook needs approval", "%d user hooks need approval"))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " · ") + " · /hooks"
}

func (m *model) hookActions(s *hooks.Source) []string {
	var acts []string
	if !m.opts.RemoteServer && s.ApprovalHash != "" {
		if s.Status != hooks.StatusApproved && s.Status != hooks.StatusUntrusted || s.Pending() {
			acts = append(acts, "Approve")
		}
		if s.Status != hooks.StatusDenied {
			acts = append(acts, "Deny")
		}
	}
	return append(acts, "Back")
}

// hookPageLines is the open page's text, wrapped so nothing is cut off, and
// how many rows of it fit, and its language.
func (m *model) hookPageLines() ([]string, int, tongue) {
	var out []string
	text, in := inFull(hookPageChrome, func(say func(string) string) []string { return hooks.DescribeIn(*m.hooksPanel.page, say) })
	for _, l := range text {
		out = append(out, strings.Split(ansi.Hardwrap(l, max(20, m.width-6), true), "\n")...)
	}
	return out, max(3, m.height-14), in
}

func (m *model) handleHooksKey(msg tea.KeyMsg) tea.Cmd {
	p, key := m.hooksPanel, msg.String()
	if p.page == nil {
		n := 0
		if p.list != nil {
			n = len(p.list.Sources)
		}
		switch key {
		case "up":
			p.cursor = max(0, p.cursor-1)
		case "down":
			p.cursor = min(max(0, n-1), p.cursor+1)
		case "enter", "right":
			if p.cursor < n {
				src := p.list.Sources[p.cursor]
				p.page, p.scroll, p.err = &src, 0, ""
				p.action = len(m.hookActions(&src)) - 1 // Back: a stray Enter decides nothing
			}
		case "esc", "ctrl+c", "q":
			m.hooksPanel = nil
		}
		return nil
	}
	acts := m.hookActions(p.page)
	lines, rows, in := m.hookPageLines()
	end := max(0, len(lines)-rows)
	p.scroll = min(p.scroll, end)
	switch key {
	case "up":
		p.action = max(0, p.action-1)
	case "down":
		p.action = min(len(acts)-1, p.action+1)
	case "pgdown", " ":
		p.scroll = min(end, p.scroll+rows)
	case "pgup":
		p.scroll = max(0, p.scroll-rows)
	case "esc", "left", "ctrl+c":
		p.page = nil
	case "enter":
		if acts[p.action] == "Back" {
			p.page = nil
			return nil
		}
		decision := hooks.Denied
		if acts[p.action] == "Approve" {
			if p.scroll < end { // nobody approves what they were not shown
				p.scroll = min(end, p.scroll+rows)
				p.err = in.say("Read to the end first (pgdn), then approve.")
				return nil
			}
			if startedby.Agent() {
				p.err = startedby.Refusal().Error()
				return nil
			}
			decision = hooks.Approved
		}
		if err := hooks.Decide(*p.page, decision); err != nil {
			p.err = i18n.T("Not saved. ") + m.errText(err, "")
			return nil
		}
		p.page, p.loading = nil, true
		said := i18n.T("Hooks approved; this counts from the next turn")
		if decision == hooks.Denied {
			said = i18n.T("Hooks denied; this counts from the next turn")
		}
		m.toast, m.toastUntil = said, time.Now().Add(4*time.Second)
		return m.loadHooks(false)
	}
	return nil
}

func (m *model) renderHooksSheet(width int) string {
	p, st := m.hooksPanel, m.styles
	var b textBuilder
	line := indentedLines(&b)
	b.WriteString(st.dim.Render(strings.Repeat("▔", max(1, width))) + "\n")
	if p.page != nil {
		lines, rows, in := m.hookPageLines()
		line(st.bold.Render(in.sayf("Hooks in %s", p.page.Label())))
		b.WriteString("\n")
		from := min(p.scroll, max(0, len(lines)-rows))
		to := min(len(lines), from+rows)
		for _, l := range lines[from:to] {
			line(l)
		}
		if len(lines) > rows {
			line(st.dim.Render(in.sayf("lines %d-%d of %d · pgup/pgdn", from+1, to, len(lines))))
		}
		b.WriteString("\n")
		if m.opts.RemoteServer && p.page.ApprovalHash != "" {
			line(st.yellow.Render(in.say("This is another machine's file: decide there, with onlybash hooks approve.")))
		}
		if p.err != "" {
			b.WriteString(errorRows(st, p.err, width))
		}
		for i, a := range m.hookActions(p.page) {
			mark := st.hit(hitEnter, i, i == p.action)
			a = in.say(a)
			if i == p.action {
				line(mark + st.cyan.Render("❯ "+a))
			} else {
				line(mark + "  " + a)
			}
		}
		b.WriteString("\n")
		line(st.dim.Render(in.say("↑/↓ to navigate · enter to select · esc to go back")))
		return b.String()
	}
	line(st.bold.Render(i18n.T("Hooks")))
	switch {
	case p.err != "":
		b.WriteString(errorRows(st, p.err, width))
	case p.list == nil:
		line(st.dim.Render(i18n.T("Loading…")))
	case len(p.list.Sources) == 0:
		line(st.dim.Render(i18n.T("No hooks. They go under \"hooks\" in .onlybash/settings.json.")))
	}
	b.WriteString("\n")
	if p.list != nil {
		for i, s := range p.list.Sources {
			glyph := st.dim.Render("◯")
			switch {
			case s.Pending() || s.Status == hooks.StatusUntrusted:
				glyph = st.yellow.Render("⚠")
			case s.Status == hooks.StatusApproved:
				glyph = st.green.Render("✔")
			case s.Status == hooks.StatusUnreadable:
				glyph = st.red.Render("✘")
			}
			prefix, name := "  ", s.Label()
			if i == p.cursor {
				prefix, name = st.cyan.Render("❯")+" ", st.cyan.Render(name)
			}
			status := i18n.Look(s.Status.StatusText())
			if n := s.PendingHooks(); n > 0 && s.Status == hooks.StatusApproved {
				status += i18n.F(", %d need approval again", n)
			}
			line(st.hit(hitEnter, i, i == p.cursor) + prefix + glyph + " " + name + "   " + st.dim.Render(i18n.N(len(s.Handlers), "%d hook", "%d hooks")+" · "+status))
		}
		for _, pr := range p.list.Problems {
			for _, l := range strings.Split(ansi.Wrap(termtext.Printable(pr), max(20, width-6), ""), "\n") {
				line(st.yellow.Render(l))
			}
		}
	}
	b.WriteString("\n")
	hint := i18n.T("↑/↓ to navigate · enter to view · esc to close")
	if p.err != "" {
		hint = i18n.Look(retryHint)
	}
	line(st.dim.Render(hint))
	return b.String()
}

// applyHookEvent shows what a hook has to say to the person: its message, a
// Stop hook that gave up, or a script held back during the run. Hooks
// withheld at the start of a run are in the start-up line and /hooks.
func (m *model) applyHookEvent(ev *core.Event) {
	str := func(k string) string { s, _ := ev.Data[k].(string); return termtext.Printable(s) }
	note := ""
	switch {
	case ev.Type == "hooks.withheld" && str("command") != "":
		note = i18n.F("hook not run, its script changed: %s · /hooks", str("command"))
	case ev.Type == "hooks.withheld" && str("kind") != "":
		note = i18n.F("the hooks in %s do not run · %s", str("file"), str("how"))
		if !strings.HasPrefix(str("how"), "cd ") { // of a folder of --add-dir: /hooks shows this one's
			note += i18n.T(" or /hooks")
		}
	case ev.Type == "hook.finished" && str("outcome") == "cap_reached":
		note = i18n.F("%s hook kept the turn going too often; it ended anyway", str("event"))
	case ev.Type == "hook.finished" && str("message") != "":
		m.hookNote(i18n.F("%s hook: %s", str("event"), str("message")))
		return
	case ev.Type == "hook.finished" && str("event") == hooks.PreToolUse && str("source") != filepath.ToSlash(config.PermissionScopeLabel(config.ScopeManaged)) && hookBroke[str("outcome")]:
		// The call may go on although nothing checked it: the person is to know.
		// An administrator's hook has hook.missed.
		m.hookNote(i18n.F("PreToolUse hook failed: %s", str("command")))
		return
	case ev.Type == "skill.command" && str("not_run") != "":
		m.hookNote(i18n.F("Not run in /%s: %s (blocked by hook: %s)", str("skill"), str("command"), str("not_run")))
		return
	case ev.Type == "skill.command" && str("hook_failed") != "":
		m.hookNote(i18n.F("Ran anyway in /%s: %s (%s)", str("skill"), str("command"), str("hook_failed")))
		return
	}
	if note != "" {
		m.flushAnswer()
		m.history = append(m.history, m.styles.dim.Render("  "+note)+"\n\n")
	}
}

// hookBroke are the outcomes of a hook without an answer.
var hookBroke = map[string]bool{"error": true, "timeout": true, "bad_output": true, "invalid": true}

// HookMissed words the hook.missed event.
func HookMissed(data map[string]any) string {
	str := func(k string) string { s, _ := data[k].(string); return termtext.Printable(s) }
	return i18n.F("Your administrator's %s hook %q %s. The run goes on without it.", str("event"), str("name"), str("why"))
}

// hookNote shows what a hook had to say, whole: it may be why it failed.
func (m *model) hookNote(note string) {
	if m.running { // else what is left is an earlier turn's, shown already
		m.flushAnswer()
	}
	m.history = append(m.history, m.styles.dim.Render("  "+wrapPrompt(termtext.Printable(note), m.contentWidth()-2))+"\n\n")
}

// applySwitchesOff shows why switches are off that the person did not turn
// off: a settings file cannot be read.
func (m *model) applySwitchesOff(ev *core.Event) {
	msg, _ := ev.Data["message"].(string)
	if msg == "" || m.opts.said(msg) {
		return
	}
	m.flushAnswer()
	m.history = append(m.history, m.styles.yellow.Render(termtext.Printable(msg))+"\n\n")
}

// said reports whether the start has told the person what msg says.
func (o *Options) said(msg string) bool {
	return o.SaidUnconfined && strings.HasPrefix(msg, sandbox.Unconfined)
}

// withheldNote collects a print-mode run's hooks.withheld events into one
// line for stderr.
type withheldNote struct {
	count int
	file  string
	how   string // for a skill or agent file
}

// see takes the next event; the line is printed when the run goes on to
// something else.
func (w *withheldNote) see(o *Options, ev *core.Event) {
	if msg, _ := ev.Data["message"].(string); ev.Type == "settings.switches_off" && msg != "" {
		if o.said(msg) {
			return
		}
		out := o.Err
		if out == nil {
			out = os.Stderr
		}
		fmt.Fprintf(out, "onlybash: %s\n", termtext.Printable(msg))
		return
	}
	if msg, _ := ev.Data["message"].(string); ev.Type == "hook.finished" && msg != "" {
		if name, _ := ev.Data["event"].(string); name == hooks.SessionStart || name == hooks.PreCompact || ev.Data["failed"] == true {
			out := o.Err
			if out == nil {
				out = os.Stderr
			}
			fmt.Fprintf(out, "onlybash: %s hook: %s\n", name, termtext.Printable(msg))
		}
	}
	if ev.Type == "hooks.withheld" {
		n, _ := ev.Data["count"].(float64)
		w.count += int(n)
		if f, _ := ev.Data["file"].(string); w.file == "" {
			w.file = f
			if kind, _ := ev.Data["kind"].(string); kind != "" {
				w.how, _ = ev.Data["how"].(string)
			}
		}
		return
	}
	if w.count == 0 {
		return
	}
	out := o.Err
	if out == nil {
		out = termtext.Terminal(os.Stderr)
	}
	then := ", then `onlybash hooks approve`"
	if w.how != "" {
		then = ", then `" + termtext.Printable(w.how) + "`"
	}
	if strings.HasPrefix(w.file, "plugin ") {
		then = "" // approved with the plugin; the list says what to do
	}
	fmt.Fprintf(out, "onlybash: %s not run (%s): see `onlybash hooks list`%s\n",
		plural(w.count, "hook was", "hooks were"), w.file, then)
	w.count, w.file, w.how = 0, "", ""
}
