package tui

// The /rewind sheet: what restoring files would do, before it is done, and
// the choice when files changed since (PRD-059). Enter applies, esc leaves.

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// rewindSheet is an open preview.
type rewindSheet struct {
	_       [0]func()
	command string
	scope   string // files or both
	n       int
	session string
	task    string
	prompt  string
	undo    bool
	plan    *snapshot.Result
	sel     int
	note    string       // why the preview is shown again
	busy    bool         // applying
	menu    *rewindMenu  // rewind_menu.go; nil for a preview
	list    *rewindList  // rewind_list.go; nil once a prompt is chosen
	back    *rewindSheet // what Esc goes back to; nil leaves
}

type rewindPreviewMsg struct{ sheet *rewindSheet }

// rewindChoice is one answer the sheet offers.
type rewindChoice struct {
	_          [0]func()
	label      string
	onConflict string // "" leaves
}

// request is the rewind the sheet stands for.
func (s *rewindSheet) request() client.RewindRequest {
	if s.undo {
		return client.RewindRequest{Undo: true}
	}
	return client.RewindRequest{TaskID: s.task, Scope: s.scope}
}

// preview fills in the plan.
func (s *rewindSheet) preview(ctx context.Context, c *client.Client) error {
	req := s.request()
	req.DryRun = true
	res, err := c.Rewind(ctx, s.session, req)
	if err != nil {
		return err
	}
	if res.Files == nil {
		res.Files = &snapshot.Result{}
	}
	s.plan, s.sel, s.busy = res.Files, 0, false
	return nil
}

func (s *rewindSheet) choices() []rewindChoice {
	leave := rewindChoice{label: i18n.T("Leave everything as it is")}
	if len(s.plan.Conflicts) == 0 {
		return []rewindChoice{{label: i18n.T("Restore"), onConflict: "refuse"}, leave}
	}
	out := []rewindChoice{{label: i18n.T("Restore the rest, keep these as they are now"), onConflict: "skip"}}
	forced := 0
	for _, c := range s.plan.Conflicts {
		if c.CanForce {
			forced++
		}
	}
	if forced > 0 {
		out = append(out, rewindChoice{label: i18n.F("Restore them too, replacing what is there now (%s; /rewind undo brings it back)", countFiles(forced)), onConflict: "force"})
	}
	return append(out, leave)
}

// apply does the restore the person chose. The server refuses when a file
// changed since the preview; then the sheet comes back with the new state.
func (s *rewindSheet) apply(ctx context.Context, c *client.Client, onConflict string) tea.Msg {
	req := s.request()
	req.OnConflict, req.ExpectedTree = onConflict, s.plan.Tree
	res, err := c.Rewind(ctx, s.session, req)
	if client.IsRewindConflict(err) {
		again := *s
		again.note = i18n.T("Files changed since the preview. Look again:")
		if perr := again.preview(ctx, c); perr == nil {
			return rewindPreviewMsg{sheet: &again}
		}
	}
	if err != nil {
		return rewindFilesMsg{command: s.command, err: err}
	}
	text, failed := restoredText(res)
	if res.Conversation != "cut" && res.Conversation != "new_session" {
		return rewindFilesMsg{command: s.command, session: s.session, text: text, failed: failed}
	}
	msg := rewoundMsg{command: s.command, prompt: s.prompt, fresh: res.Conversation == "new_session",
		note:   i18n.T("Rewound the conversation to before this prompt; it is back in the input. ") + text,
		target: rewindTarget{n: s.n, session: s.session, task: s.task}}
	if !msg.fresh {
		entries, _, err := transcriptPrompts(ctx, c, s.session)
		if err != nil {
			msg.note += i18n.T(" The conversation could not be drawn again; /resume opens it.")
		}
		msg.entries = entries
	}
	return msg
}

// restoredText says what a restore did.
func restoredText(res *client.RewindResult) (text string, failed bool) {
	f := res.Files
	if f == nil {
		f = &snapshot.Result{}
	}
	back, gone := countFiles(len(f.Restored)), countFiles(len(f.Deleted))
	switch {
	case len(f.Restored)+len(f.Deleted) == 0:
		text = i18n.T("No files needed restoring.")
	case len(f.Deleted) == 0:
		text = i18n.F("Restored %s. /rewind undo takes that back.", back)
	case len(f.Restored) == 0:
		text = i18n.F("Deleted %s. /rewind undo takes that back.", gone)
	default:
		text = i18n.F("Restored %s, deleted %s. /rewind undo takes that back.", back, gone)
	}
	if len(f.Failed) > 0 {
		for i, name := range slices.Concat(f.Restored, f.Deleted) {
			if i == 5 {
				text += "\n" + i18n.F("… and %d more", len(f.Restored)+len(f.Deleted)-i)
				break
			}
			if i < len(f.Restored) {
				text += "\n" + i18n.F("Restored: %s", showPath(name))
			} else {
				text += "\n" + i18n.F("Deleted: %s", showPath(name))
			}
		}
	}
	if n := len(f.Skipped); n > 0 {
		text += i18n.F(" Left %s as they are.", countFiles(n))
	}
	for i, x := range f.Failed {
		if i == 5 {
			text += "\n" + i18n.F("… and %d more", len(f.Failed)-i)
			break
		}
		text += "\n" + i18n.F("Not restored: %s: %s", showPath(x.Path), x.Reason)
	}
	if len(f.Failed) > 0 && res.Scope == "both" {
		text += "\n" + i18n.T("The conversation was not rewound.")
	}
	if len(f.Failed) > 0 {
		text += "\n" + i18n.T("The same rewind again restores the rest.")
	}
	if res.ConversationError != "" {
		text += "\n" + i18n.T("The conversation was not rewound: ") + res.ConversationError
	}
	return text, len(f.Failed) > 0 || res.ConversationError != ""
}

// conflictText explains the server's conflict reasons.
func conflictText(reason string) string {
	switch reason {
	case snapshot.ReasonEditedSince:
		return i18n.T("changed after the agent's last turn")
	case snapshot.ReasonEditedBetween:
		return i18n.T("changed between two turns")
	case snapshot.ReasonShared:
		return i18n.T("another conversation was working here too")
	case snapshot.ReasonUnfinished:
		return i18n.T("the turn was cut off, so who changed it is not known")
	case snapshot.ReasonMissingBlob:
		return i18n.T("git no longer has the old content; stays as it is")
	case snapshot.ReasonWasIgnored:
		return i18n.T("git ignored it before, so the old content is not known; stays as it is")
	case snapshot.ReasonNotCaptured:
		return i18n.T("no snapshot holds what is there now; stays as it is")
	case snapshot.ReasonSymlinkParent:
		return i18n.T("its folder is a symlink now; stays as it is")
	case snapshot.ReasonTooLarge:
		return i18n.T("too large for snapshots; stays as it is")
	case snapshot.ReasonNested:
		return i18n.T("in a repository of its own; stays as it is")
	}
	return i18n.T("not covered by snapshots; stays as it is")
}

// showPath makes a file name safe to print: names may hold escapes.
func showPath(p string) string {
	if strings.IndexFunc(p, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return strconv.Quote(p)
	}
	return p
}

// handleRewindKey drives the sheet.
func (m *model) handleRewindKey(msg tea.KeyMsg) tea.Cmd {
	s := m.rewindPanel
	if s.list != nil {
		return m.handleRewindListKey(msg)
	}
	if s.menu != nil {
		return m.handleRewindMenuKey(msg)
	}
	if s.busy {
		return nil // the answer is on its way
	}
	choices := s.choices()
	leave := func() tea.Cmd {
		m.leaveRewind()
		return nil
	}
	switch msg.String() {
	case "up", "k", "shift+tab":
		s.sel = max(0, s.sel-1)
	case "down", "j", "tab":
		s.sel = min(len(choices)-1, s.sel+1)
	case "esc", "ctrl+c", "q":
		return leave()
	case "enter":
		pick := choices[s.sel]
		if pick.onConflict == "" {
			return leave()
		}
		s.busy = true
		c, sheet := m.opts.Client, *s
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), rewindTimeout)
			defer cancel()
			return sheet.apply(ctx, c, pick.onConflict)
		}
	}
	return nil
}

// rewindRows is how many paths each list of the sheet shows.
const rewindRows = 8

// renderRewindSheet draws the preview in place of the prompt box.
func (m *model) renderRewindSheet(width int) string {
	st, s := m.styles, m.rewindPanel
	if width <= 0 {
		width = 80
	}
	var b textBuilder
	line := cutLines(&b, "  ", max(10, width-4))
	para := func(text string) {
		for _, l := range strings.Split(ansi.Wrap(text, max(10, width-4), "/"), "\n") {
			b.WriteString("  " + l + "\n")
		}
	}
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n")
	title := i18n.F("Restore files to before prompt %d", s.n)
	if s.list != nil {
		title = i18n.T("Rewind to before a prompt")
	} else if s.menu != nil {
		title = i18n.F("Rewind to prompt %d", s.n)
	} else if s.undo {
		title = i18n.T("Undo the last restore")
	} else if s.scope == "both" {
		title = i18n.F("Rewind the conversation and files to before prompt %d", s.n)
	}
	line(st.bold.Render(title))
	if s.prompt != "" {
		line(st.dim.Render("“" + firstLine(s.prompt) + "”"))
	}
	if s.note != "" {
		para(st.yellow.Render(s.note))
	}
	b.WriteString("\n")
	if s.list != nil {
		m.renderRewindList(&b, line, max(10, width-4))
		return b.String()
	}
	if s.menu != nil {
		m.renderRewindMenu(&b, line)
		return b.String()
	}
	paths := func(head string, names []string) {
		if len(names) == 0 {
			return
		}
		line(head)
		for i, n := range names {
			if i == rewindRows && len(names) > rewindRows+1 {
				line(st.dim.Render(i18n.F("  … and %d more", len(names)-i)))
				break
			}
			line("  " + showPath(n))
		}
	}
	paths(i18n.F("Restore %s:", countFiles(len(s.plan.Restored))), s.plan.Restored)
	paths(i18n.F("Delete %s created since:", countFiles(len(s.plan.Deleted))), s.plan.Deleted)
	if len(s.plan.Restored)+len(s.plan.Deleted)+len(s.plan.Conflicts) == 0 {
		line(i18n.T("No files need restoring."))
	}
	if len(s.plan.Conflicts) > 0 {
		names := make([]string, len(s.plan.Conflicts))
		for i, c := range s.plan.Conflicts {
			names[i] = c.Path
		}
		line(st.yellow.Render(i18n.F("%s cannot be restored without asking:", countFiles(len(names)))))
		for i, c := range s.plan.Conflicts {
			if i == rewindRows && len(names) > rewindRows+1 {
				line(st.dim.Render(i18n.F("  … and %d more", len(names)-i)))
				break
			}
			line("  " + showPath(c.Path) + st.dim.Render(" · "+conflictText(c.Reason)))
		}
	}
	if n := len(s.plan.NotCovered); n > 0 {
		para(st.dim.Render(i18n.F("Not covered by snapshots, never touched: %s%s", showPath(s.plan.NotCovered[0].Path), andMore(n-1))))
	}
	b.WriteString("\n")
	if s.busy {
		line(i18n.T("Restoring…"))
		return b.String()
	}
	for i, c := range s.choices() {
		mark, text := "  ", c.label
		if i == s.sel {
			mark, text = "❯ ", st.bold.Render(c.label)
		}
		line(st.hit(hitEnter, i, i == s.sel) + mark + text)
	}
	b.WriteString("\n")
	line(st.dim.Render(i18n.T("↑/↓ to choose · enter to apply · ") + s.escHint()))
	return b.String()
}

func andMore(n int) string {
	if n <= 0 {
		return ""
	}
	return i18n.F(" and %d more", n)
}
