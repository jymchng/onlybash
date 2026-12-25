package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/errs"
)

// rewoundMsg reports /rewind: the conversation now ends before prompt.
type rewoundMsg struct {
	command   string
	list      []string              // /rewind with no argument: the prompts, oldest first
	entries   []map[string]any      // what is left
	prompt    string                // the prompt rewound to, put back in the input
	files     []string              // what came of its @file mentions
	fresh     bool                  // rewound past the first prompt: start a new session
	note      string                // said instead of the usual line
	filesNo   string                // with list: why files cannot be restored
	target    rewindTarget          // what was rewound to
	keepInput bool                  // what is typed stays
	summary   *client.CompactResult // of a part (rewind_menu.go)
	err       error
}

// rewindTarget is a prompt /rewind went back to. It stays known after its
// conversation was cut, so "/rewind n both" can still follow "/rewind n".
type rewindTarget struct {
	n       int
	session string
	task    string
}

// rewindFilesMsg reports a restore of files only.
type rewindFilesMsg struct {
	_       [0]func()
	command string
	session string
	text    string
	failed  bool
	err     error // nothing was restored
}

const rewindUsage = "usage: /rewind [n] · /rewind n conversation, files or both · /rewind undo"

// rewindTimeout bounds the restoring commands; the server gives the
// snapshot it takes first up to 30 seconds.
const rewindTimeout = 55 * time.Second

// rewindCommand runs /rewind. With no argument it lists the prompts of this
// conversation; /rewind n opens a menu of what can be done with prompt n.
// "/rewind n conversation" drops it and everything after it from the
// conversation (what the model remembers) and puts the prompt back in the
// input to edit or resend, "/rewind n files" puts the files back that the
// turns since changed, "/rewind n both" does both, each after a preview, and
// "/rewind undo" takes the last restore of files back (PRD-059).
func (m *model) rewindCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/rewind " + args)
	c, id := m.opts.Client, m.sessionID
	fields := strings.Fields(args)
	sel, scope := "", "conversation"
	if len(fields) > 0 {
		sel = fields[0]
	}
	if len(fields) == 2 {
		scope = fields[1]
	}
	if len(fields) > 2 || sel == "undo" && len(fields) > 1 || scope != "conversation" && scope != "files" && scope != "both" {
		m.sessionReply(command, rewindUsage, true)
		return nil
	}
	// After a rewind past the first prompt there is no session any more,
	// but its files can still be restored, and a restore undone.
	earlier := (sel == "undo" && m.restoredIn != "") || (scope != "conversation" && m.rewound.task != "")
	if c == nil || id == "" && !earlier {
		text := "Nothing to rewind yet."
		if m.previous != "" {
			text += " /resume " + m.previous + " (previous session) goes back to before /clear."
		}
		m.sessionReply(command, text, m.previous == "")
		return nil
	}
	if m.running {
		m.sessionReply(command, "Wait for the turn to finish before rewinding.", true)
		return nil
	}
	// Snapshots of a large folder take a while; the answer clears this.
	m.toast, m.toastUntil = "Reading the prompts…", time.Now().Add(rewindTimeout)
	if sel == "undo" || scope != "conversation" {
		m.toast = "Comparing the files…"
	}
	if sel == "undo" {
		return undoRestore(c, command, id, m.restoredIn)
	}
	if scope != "conversation" {
		return m.previewRewind(command, sel, scope)
	}
	if len(fields) == 1 {
		return m.openRewindMenu(command, sel)
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		entries, prompts, err := transcriptPrompts(ctx, c, id)
		if err != nil {
			return rewoundMsg{command: command, err: err}
		}
		// What the turns changed; an older server does not know.
		info, ierr := c.RewindInfo(ctx, id)
		if ierr != nil || len(info.Prompts) != len(prompts) {
			info = nil
		}
		if sel == "" {
			var list []string
			for i, at := range prompts {
				shown := shownOf(entries[at])
				s, _ := entries[at]["content"].(string)
				s = firstLine(cmp.Or(typedPrompt(shown.Label()), s))
				if info != nil {
					s += changesLabel(info.Prompts[i])
				}
				list = append(list, s)
			}
			msg := rewoundMsg{command: command, list: list}
			if info != nil {
				msg.filesNo = info.FilesOff
			}
			return msg
		}
		n, err := strconv.Atoi(sel)
		if err != nil || n < 1 || n > len(prompts) {
			return rewoundMsg{command: command, err: noSuchPrompt(sel, len(prompts))}
		}
		cut := prompts[n-1]
		shown := shownOf(entries[cut])
		prompt, files := typedPrompt(shown.Text), shown.Files
		msg := rewoundMsg{command: command, prompt: prompt, files: files, fresh: n == 1, target: rewindTarget{n: n, session: id}}
		if info != nil {
			msg.target.task = info.Prompts[n-1].TaskID
			changed := false
			for _, p := range info.Prompts[n-1:] {
				changed = changed || p.Files > 0
			}
			if changed && info.Prompts[n-1].CanRestoreFiles {
				msg.note = fmt.Sprintf("Rewound the conversation to before this prompt; it is back in the input. Files changed since then are as the agent left them: /rewind %d both puts them back too.", n)
			}
		}
		if n == 1 {
			// Nothing of the conversation is left: go on in a new session.
			return msg
		}
		msg.entries = entries[:cut]
		if err := c.PutTranscript(ctx, id, map[string]any{"entries": msg.entries}); err != nil {
			return rewoundMsg{command: command, err: err}
		}
		return msg
	}
}

//go:noinline
func noSuchPrompt(sel string, n int) error {
	return errs.Errorf("no prompt %q: /rewind lists them (1–%d)", sel, n)
}

// transcriptPrompts fetches a conversation and where its prompts are.
func transcriptPrompts(ctx context.Context, c *client.Client, id string) (entries []map[string]any, prompts []int, err error) {
	tr, err := c.Transcript(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	raw, _ := tr["entries"].([]any)
	for _, v := range raw {
		e, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if role, _ := e["role"].(string); role == "user" {
			if s, _ := e["content"].(string); strings.TrimSpace(s) != "" {
				prompts = append(prompts, len(entries))
			}
		}
		entries = append(entries, e)
	}
	return entries, prompts, nil
}

// changesLabel is " · 3 files +42 -17", or "" when the turn changed none.
func changesLabel(p client.RewindPrompt) string {
	if p.Files == 0 {
		return ""
	}
	return fmt.Sprintf(" · %s +%d -%d", countFiles(p.Files), p.Insertions, p.Deletions)
}

//go:noinline
func countFiles(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

// rewindListText numbers the prompts for /rewind.
func rewindListText(list []string) string {
	if len(list) == 0 {
		return "No prompts to rewind to. Send one first."
	}
	var b textBuilder
	b.WriteString("Choose a prompt with /rewind <n>: go back to before it, with or without the files, or have the messages from it on, or before it, summarized:")
	for i, p := range list {
		fmt.Fprintf(&b, "\n%2d. %s", i+1, p)
	}
	return b.String()
}

// previewRewind asks the server what restoring would do and opens the
// sheet with the answer.
func (m *model) previewRewind(command, sel, scope string) tea.Cmd {
	c, id, last := m.opts.Client, m.sessionID, m.rewound
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), rewindTimeout)
		defer cancel()
		fail := func(err error) tea.Msg {
			return rewindFilesMsg{command: command, err: err}
		}
		n, err := strconv.Atoi(sel)
		if err != nil || n < 1 {
			return fail(errors.New(rewindUsage))
		}
		s := &rewindSheet{command: command, scope: scope, n: n, session: id}
		var info *client.RewindInfo
		count := 0
		if id != "" {
			if info, err = c.RewindInfo(ctx, id); err != nil {
				if client.IsNotFound(err) {
					err = errors.New("this server cannot restore files; restart it to run the current version")
				}
				return fail(err)
			}
			count = len(info.Prompts)
		}
		switch {
		case n <= count:
			p := info.Prompts[n-1]
			if !p.CanRestoreFiles {
				return fail(errs.Errorf("files cannot be restored: %s. /rewind %d rewinds the conversation only", strings.TrimSuffix(p.Reason, "."), n))
			}
			s.task, s.prompt = p.TaskID, typedPrompt(p.Text)
			if scope == "both" {
				// The whole prompt goes back in the input, not the list's
				// shortened one.
				entries, prompts, err := transcriptPrompts(ctx, c, id)
				if err != nil {
					return fail(err)
				}
				if n > len(prompts) {
					return fail(noSuchPrompt(sel, len(prompts)))
				}
				s.prompt = typedPrompt(shownOf(entries[prompts[n-1]]).Text)
			}
		case last.n == n && last.task != "" && (id == "" || id == last.session):
			// /rewind n already cut the conversation; its files are left.
			s.scope, s.session, s.task = "files", last.session, last.task
		default:
			return fail(noSuchPrompt(sel, count))
		}
		if err := s.preview(ctx, c); err != nil {
			return fail(err)
		}
		return rewindPreviewMsg{sheet: s}
	}
}

// undoRestore takes the last restore back: at once when nothing stands in
// the way, else through the sheet. restored is the session files were last
// restored in, when this terminal did it.
func undoRestore(c *client.Client, command, id, restored string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), rewindTimeout)
		defer cancel()
		fail := func(err error) tea.Msg {
			return rewindFilesMsg{command: command, err: err}
		}
		if id != "" {
			if info, err := c.RewindInfo(ctx, id); err == nil && info.UndoSummary {
				if _, err := c.Rewind(ctx, id, client.RewindRequest{Undo: true, Scope: "summary"}); err != nil {
					return fail(err)
				}
				msg := rewoundMsg{command: command, keepInput: true, note: "The summarized messages are back in the conversation."}
				msg.reload(c, id)
				return msg
			}
		}
		if restored != "" && restored != id {
			// The restore may have been in the conversation before this one.
			if id == "" {
				id = restored
			} else if info, err := c.RewindInfo(ctx, id); err == nil && !info.CanUndo {
				id = restored
			}
		}
		s := &rewindSheet{command: command, scope: "files", session: id, undo: true}
		if err := s.preview(ctx, c); err != nil {
			return fail(err)
		}
		if len(s.plan.Conflicts) > 0 {
			return rewindPreviewMsg{sheet: s}
		}
		return s.apply(ctx, c, "refuse")
	}
}
