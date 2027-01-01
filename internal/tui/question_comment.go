package tui

// The comment field of a permission prompt, as Claude Code's: Tab on Yes or
// No opens it on that row, Enter sends the answer with the comment, Tab (or
// Shift+Tab) closes it and keeps the text. While it is open every other key
// is text or does nothing: none may answer by accident.

import (
	"encoding/json"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/termtext"
)

// commentRows is how many rows of a long comment show while it is typed.
const commentRows = 6

// takesComment reports whether the cursor is on an option with a comment
// field. The daemon says which: an older one would drop the comment.
//
//go:noinline
func (s *questionSheet) takesComment() bool {
	if !s.single() || s.tab != 0 || s.questions[0].Kind != core.QuestionPermission {
		return false
	}
	opts := s.questions[0].Options
	return s.cursor[0] < len(opts) && opts[s.cursor[0]].Comment
}

// whyNoComment says so where Tab opens no field.
func (s *questionSheet) whyNoComment(say tongue) string {
	if !slices.ContainsFunc(s.questions[0].Options, func(o core.QuestionOption) bool { return o.Comment }) {
		return say.say(i18n.Mark("no comment here: this session's daemon is older"))
	}
	return say.say(i18n.Mark("only Yes and No take a comment"))
}

func (m *model) toggleComment() tea.Cmd {
	s := m.question
	s.comment, s.vim = !s.comment, nil
	if s.comments == nil {
		s.comments = map[int]string{}
	}
	if s.comment && s.counting() {
		return m.holdQuestion() // they are writing: no time limit
	}
	return nil
}

// commentKey takes a key while the field is open.
func (m *model) commentKey(msg tea.KeyMsg) tea.Cmd {
	s := m.question
	if m.vimOtherKey(msg) {
		return nil
	}
	row := s.cursor[0]
	switch msg.Type {
	case tea.KeyTab, tea.KeyShiftTab:
		return m.toggleComment()
	case tea.KeyEnter:
		return m.selectQuestionRow()
	case tea.KeyEsc, tea.KeyCtrlC:
		// The prompt's "No", without the comment.
		s.comment = false
		return m.handleQuestionKey(tea.KeyMsg{Type: tea.KeyEsc})
	case tea.KeyBackspace:
		if r := []rune(s.comments[row]); len(r) > 0 {
			s.comments[row] = string(r[:len(r)-1])
		}
	case tea.KeyRunes, tea.KeySpace:
		if msg.Alt {
			return nil
		}
		text := string(msg.Runes)
		if text == "" {
			text = " "
		}
		s.comments[row] += vimOneLine(text)
	}
	return nil
}

// givenComment is the comment that goes with the answer: that of the field
// that is open.
func (s *questionSheet) givenComment() string {
	if !s.comment {
		return ""
	}
	text, _ := termtext.Visible(s.comments[s.cursor[0]])
	return strings.TrimSpace(text)
}

// commentLines draws the open field, the end of a long text.
func (s *questionSheet) commentLines(st *styles, width int, say tongue) []string {
	if !s.comment {
		return nil
	}
	text := s.comments[s.cursor[0]]
	if text == "" {
		what := say.say(i18n.Mark("what to do next"))
		if s.cursor[0] > 0 {
			what = say.say(i18n.Mark("what to do differently"))
		}
		return []string{st.dim.Render(what) + "█"}
	}
	if s.vim != nil {
		text, _ = s.vimOtherText(say)
	} else {
		text += "█"
	}
	return fieldLines(text, max(10, width-9))
}

// fieldLines draws the text of a field, with its cursor in it: the end of a long
// one, so that the question stays in view.
func fieldLines(text string, width int) []string {
	var lines []string
	for line := range strings.SplitSeq(text, "\n") {
		lines = append(lines, strings.Split(ansi.Wrap(shownText(line), width, ""), "\n")...)
	}
	if cut := len(lines) - commentRows; cut > 0 {
		// Keep the cursor in view: vim mode can move it up.
		at := 0
		for i, l := range lines {
			if strings.Contains(l, "█") {
				at = i
			}
		}
		from := max(0, at-commentRows+1)
		lines = lines[from:min(len(lines), from+commentRows)]
		if from > 0 {
			lines[0] = "…" + ansi.TruncateLeft(lines[0], 1, "")
		}
	}
	return lines
}

func (s *questionSheet) commentHint(width int, say tongue) string {
	if s.comment {
		esc := say.say(i18n.Mark("esc to decline"))
		if s.vim != nil && s.vim.mode == vimInsert {
			esc = say.say(i18n.Mark("esc for NORMAL mode"))
		}
		return say.say(i18n.Mark("enter to send · tab to close · ")) + esc
	}
	hint := say.say(i18n.Mark("enter to submit · tab to add a comment · esc to cancel"))
	if long := say.say(i18n.Mark("↑/↓ to navigate · ")) + hint; ansi.StringWidth(long)+2 <= width {
		return long
	}
	return hint
}

// commentLine shows under a tool's result what the person said about it.
func commentLine(o *Options, comment string) string {
	return "     " + stylesFor(o).cyan.Render(i18n.F("You said: %s", oneLine(shownText(comment)))) + "\n"
}

// transcriptComment finds the person's comment in a recorded tool result.
func transcriptComment(content string) (comment string, declined bool) {
	if !strings.Contains(content, runtime.CommentField) && !strings.Contains(content, runtime.DeclinedComment) {
		return "", false
	}
	var r map[string]json.RawMessage
	if json.Unmarshal([]byte(content), &r) != nil {
		return "", false
	}
	text := func(key string) (s string) { _ = json.Unmarshal(r[key], &s); return s }
	if c, ok := strings.CutPrefix(text("error"), runtime.DeclinedComment); ok {
		return c, true
	}
	comment, _ = strings.CutPrefix(text(runtime.CommentField), runtime.ApprovedComment)
	return comment, false
}
