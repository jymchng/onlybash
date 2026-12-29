package tui

// The menu of /rewind n, after Claude Code's documentation: restore files,
// the conversation or both, or have the part from the prompt on, or the one
// before it, summarized.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/i18n"
)

// rewindMenu is what there is to choose for one prompt.
type rewindMenu struct {
	rows  []rewindRow
	wish  string // for the summary
	stop  func() // ends the summary that is being made
	whole bool   // n is of the whole conversation (rewind_whole.go)
}

type rewindRow struct{ label, does string } // does: conversation, files, both, from, up_to; "" leaves

func (r rewindRow) summary() bool { return r.does == "from" || r.does == "up_to" }

const summaryTimeout = 5 * time.Minute

// openRewindMenu asks the server what can be done with prompt n.
func (m *model) openRewindMenu(command, sel string) tea.Cmd {
	c, id := m.opts.Client, m.sessionID
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), rewindTimeout)
		defer cancel()
		entries, prompts, info, err := rewindPrompts(ctx, c, id)
		if err != nil {
			return rewoundMsg{command: command, err: err}
		}
		n, err := strconv.Atoi(sel)
		if err != nil || n < 1 || n > len(prompts) {
			return rewoundMsg{command: command, err: noSuchPrompt(sel, len(prompts))}
		}
		s := &rewindSheet{command: command, n: n, session: id, prompt: typedPrompt(shownOf(entries[prompts[n-1]]).Text), menu: &rewindMenu{}}
		add := func(label, does string) { s.menu.rows = append(s.menu.rows, rewindRow{label, does}) }
		files := false
		if info == nil {
			info = &client.RewindInfo{}
		} else {
			s.task = info.Prompts[n-1].TaskID
			for _, p := range info.Prompts[n-1:] {
				files = files || p.Files > 0 || p.Unfinished
			}
			files = files && info.Prompts[n-1].CanRestoreFiles
		}
		if files {
			add(i18n.T("Restore files and conversation"), "both")
		}
		add(i18n.T("Restore conversation"), "conversation")
		if files {
			add(i18n.T("Restore files"), "files")
		}
		s.menu.whole = len(info.Entries) > 0
		if info.Summaries && !info.Prompts[n-1].Summarized {
			add(i18n.T("Summarize from here"), "from")
			if n > 1 {
				add(i18n.T("Summarize up to here"), "up_to")
			}
		}
		add(i18n.T("Never mind"), "")
		return rewindPreviewMsg{sheet: s}
	}
}

// handleRewindMenuKey drives the menu. On a row for a summary, what is typed
// is the wish for it.
func (m *model) handleRewindMenuKey(msg tea.KeyMsg) tea.Cmd {
	s := m.rewindPanel
	u, key := s.menu, msg.String()
	if s.busy {
		if key == "esc" || key == "ctrl+c" {
			u.stop()
		}
		return nil
	}
	writes := u.rows[s.sel].summary()
	switch {
	case key == "up" || key == "shift+tab":
		s.sel = max(0, s.sel-1)
	case key == "down" || key == "tab":
		s.sel = min(len(u.rows)-1, s.sel+1)
	case key == "esc" || key == "ctrl+c":
		return m.pickRewind(rewindRow{})
	case key == "enter":
		return m.pickRewind(u.rows[s.sel])
	case len(key) == 1 && key[0] >= '1' && int(key[0]-'1') < len(u.rows) && (u.wish == "" || !writes) && !msg.Paste:
		s.sel = int(key[0] - '1')
		return m.pickRewind(u.rows[s.sel])
	case !writes:
	case key == "backspace":
		if r := []rune(u.wish); len(r) > 0 {
			u.wish = string(r[:len(r)-1])
		}
	case key == "ctrl+u":
		u.wish = ""
	case !msg.Alt && (msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace):
		u.wish += strings.Map(func(r rune) rune {
			if r < ' ' || r == 0x7f {
				return ' '
			}
			return r
		}, string(msg.Runes))
	}
	return nil
}

// pickRewind does what a row says.
func (m *model) pickRewind(row rewindRow) tea.Cmd {
	s := m.rewindPanel
	switch {
	case row.does == "":
		m.leaveRewind()
		return nil
	case !row.summary():
		step := m.rewindStep(m.rewindCommand(strconv.Itoa(s.n) + " " + row.does))
		m.rewindPanel = nil
		return step
	}
	ctx, cancel := context.WithTimeout(context.Background(), summaryTimeout)
	s.busy, s.menu.stop = true, cancel
	c, does, wish, whole := m.opts.Client, row.does, strings.TrimSpace(s.menu.wish), s.menu.whole
	return func() tea.Msg {
		defer cancel()
		res, err := c.SummarizePart(ctx, s.session, does, s.n, whole, s.task, wish)
		if err != nil {
			if errors.Is(ctx.Err(), context.Canceled) {
				err = errors.New(i18n.T("stopped; the conversation is as it was"))
			}
			return rewoundMsg{command: s.command, err: err}
		}
		was, is := humanTokens(int64(res.TokensBefore)), humanTokens(int64(res.TokensAfter))
		msg := rewoundMsg{command: s.command, summary: res, note: i18n.F("Summarized the conversation up to this prompt · %s → %s tokens. /rewind undo brings the messages back.", was, is)}
		if does == "from" {
			msg.note = i18n.F("Summarized the conversation from this prompt · %s → %s tokens. It is back in the input. /rewind undo brings the messages back.", was, is)
		}
		if does == "from" {
			msg.prompt, msg.target = s.prompt, rewindTarget{n: s.n, session: s.session, task: s.task}
		}
		msg.reload(c, s.session)
		return msg
	}
}

// reload fetches what the conversation is now.
func (msg *rewoundMsg) reload(c *client.Client, session string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	entries, _, err := transcriptPrompts(ctx, c, session)
	if err != nil {
		msg.note += i18n.T(" The conversation could not be drawn again; /resume opens it.")
	}
	msg.entries = entries
}

func (m *model) renderRewindMenu(b *textBuilder, line func(string)) {
	st, s := m.styles, m.rewindPanel
	if s.busy {
		line(i18n.T("Summarizing… esc to cancel"))
		return
	}
	for i, r := range s.menu.rows {
		text := fmt.Sprintf("%d. %s", i+1, r.label)
		mark := "  "
		if i == s.sel {
			mark, text = "❯ ", st.bold.Render(text)
		}
		if wish := s.menu.wish; r.summary() && i == s.sel && wish != "" {
			if r := []rune(wish); len(r) > 30 {
				wish = "…" + string(r[len(r)-29:])
			}
			text += " · " + wish + "▏"
		} else if r.summary() {
			text += st.dim.Render(i18n.T(" · add context (optional)"))
		}
		line(st.hit(hitEnter, i, i == s.sel) + mark + text)
	}
	b.WriteString("\n")
	line(st.dim.Render(i18n.T("↑/↓ or a number · enter to apply · ") + s.escHint()))
}

// countSummary adds what a summary cost, also one that failed.
func (m *model) countSummary(msg *rewoundMsg) {
	if r := msg.summary; r != nil {
		m.addSessionCost(r.CostUSD)
		m.sessTokens += r.Tokens
		for _, s := range r.HookMessages {
			msg.note += "\n" + s
		}
	}
	var failed *client.APIError
	if errors.As(msg.err, &failed) && failed.Usage != nil {
		m.addSessionCost(failed.Usage.CostUSD) // spent all the same
		m.sessTokens += failed.Usage.Tokens
	}
}
