package tui

// Terminal notifications (PRD-072): when the session has nothing left to do,
// stopped with an error or asks something while the person is away, their
// terminal tells them once. The setting is Claude Code's
// preferredNotifChannel.

import (
	"io"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

const (
	// awayAfter is how long no key means "away" in a terminal that has never
	// said whether it has the focus.
	awayAfter = 30 * time.Second
	// settleTime lets the next turn begin before "finished" is said: a
	// message, or a background agent's answer, may start one at once.
	settleTime = 3 * time.Second
)

type notice int

const (
	noticeDone notice = iota
	noticeFailed
	noticeAsk
	noticeKinds
)

type focusState int8

const (
	focusUnknown focusState = iota // no report yet, and maybe never
	focusHere
	focusAway
)

// turnEnd is how the last turn ended, for the notice.
type turnEnd int8

const (
	turnEndedWell turnEnd = iota
	turnFailed
	turnStopped // interrupted or cancelled: a person did it
)

// notifier is the model's notification state, shared by the model's copies.
// The zero value is off.
type notifier struct {
	channel string // one of config.NotifChannels but auto; "" is off
	tmux    bool
	focus   focusState
	lastKey time.Time
	sent    [noticeKinds]bool // during this absence
	turnEnd turnEnd
	reply   string // how the last turn's answer begins
}

// newNotifier reads the setting and the terminal's environment.
func newNotifier(setting string, getenv func(string) string) notifier {
	n := notifier{channel: setting, tmux: getenv("TMUX") != "", lastKey: time.Now()}
	terminal := knownTerminal(getenv)
	switch setting {
	case "terminal_bell", "iterm2", "iterm2_with_bell", "ghostty", "kitty":
	case "notifications_disabled":
		return notifier{}
	default: // auto, and anything unknown
		if n.channel = terminal; terminal == "" {
			return notifier{}
		}
	}
	if terminal != "" && !n.tmux {
		n.focus = focusHere // it reports changes, so none means still here
	}
	return n
}

// knownTerminal is the channel of a terminal that shows desktop
// notifications, or "". TERM is this terminal's own; the other variables are
// inherited, so they count only when TERM_PROGRAM names no other terminal
// started from it.
func knownTerminal(getenv func(string) string) string {
	if getenv("STY") != "" {
		return "" // GNU screen passes no such sequence on
	}
	switch getenv("TERM") {
	case "xterm-kitty":
		return "kitty"
	case "xterm-ghostty":
		return "ghostty"
	}
	switch getenv("TERM_PROGRAM") {
	case "iTerm.app":
		return "iterm2"
	case "ghostty":
		return "ghostty"
	case "", "tmux":
		switch {
		case getenv("KITTY_WINDOW_ID") != "":
			return "kitty"
		case getenv("GHOSTTY_RESOURCES_DIR") != "":
			return "ghostty"
		case getenv("LC_TERMINAL") == "iTerm2":
			return "iterm2"
		}
	}
	return ""
}

// text is what the terminal shows without a preview. The folder's name may
// come from a repository, so only printable characters of it are kept.
func (k notice) text(folder string) string {
	s := i18n.T("OnlyBash finished")
	switch k {
	case noticeFailed:
		s = i18n.T("OnlyBash stopped with an error")
	case noticeAsk:
		s = i18n.T("OnlyBash needs an answer")
	}
	name := strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, filepath.Base(folder))
	if r := []rune(name); len(r) > 40 {
		name = string(r[:39]) + "…"
	}
	if folder == "" || strings.Trim(name, `./\ `) == "" {
		return s
	}
	return i18n.F("%s in %s", s, name)
}

// sequence is the bytes that make the terminal show text.
func (n notifier) sequence(text string) string {
	const bel = "\a"
	osc := ""
	switch n.channel {
	case "terminal_bell":
		return bel
	case "iterm2", "iterm2_with_bell", "ghostty":
		osc = "\x1b]9;" + text + bel
	case "kitty":
		osc = "\x1b]99;;" + text + "\x1b\\"
	default:
		return ""
	}
	if n.tmux {
		osc = throughTmux(osc)
	}
	if n.channel == "iterm2_with_bell" {
		osc += bel
	}
	return osc
}

// throughTmux has tmux hand osc on, when allow-passthrough is on; else it
// drops it.
func throughTmux(osc string) string {
	return "\x1bPtmux;" + strings.ReplaceAll(osc, "\x1b", "\x1b\x1b") + "\x1b\\"
}

// here records that the person is at the terminal, which ends an absence.
func (n *notifier) here() {
	n.lastKey = time.Now()
	n.sent = [noticeKinds]bool{}
	if n.focus == focusAway {
		n.focus = focusHere
	}
}

func (n notifier) away() bool {
	return n.focus == focusAway || n.focus == focusUnknown && time.Since(n.lastKey) >= awayAfter
}

// noticeMsg asks, after a delay, whether the notice is still due.
type noticeMsg struct {
	kind  notice
	turn  int
	asked string // the question's approval ID
}

// presence takes the messages that say whether the person is here, and the
// notices that are due. done means Update has nothing more to do with msg.
func (m *model) presence(msg tea.Msg) (cmd tea.Cmd, done bool) {
	switch msg.(type) {
	case tea.FocusMsg:
		m.clicked().cameAt = time.Now()
	case tea.MouseMsg: // it may come before that
		if m.notify.focus == focusAway {
			m.clicked().cameAt = time.Now()
		}
	}
	switch msg := msg.(type) {
	case tea.KeyMsg, tea.MouseMsg:
		if _, key := msg.(tea.KeyMsg); key && m.sel != nil {
			m.sel.click.armed = 0
		}
		m.notify.here()
		m.question.wait()
	case tea.FocusMsg:
		m.notify.here()
		m.question.wait()
		m.notify.focus = focusHere
		m.reloadTheme()
		return m.askBackground(), true
	case tea.BlurMsg:
		m.notify.focus = focusAway
		m.question.wait()
		return m.planRecap(), true
	case noticeMsg:
		return m.sendNotice(msg), true
	case hookNoticeMsg:
		return m.sendHookNotice(msg), true
	}
	return nil, false
}

// atWork reports whether the session goes on without the person.
func (m *model) atWork() bool {
	return m.running || m.compacting || m.shellRunning || m.canDrainQueue() ||
		m.goal != nil && !m.goal.paused || m.flowRunning() || m.backgroundAgentsWorking()
}

func (m *model) flowRunning() bool {
	return m.flow.active() && m.flow.run.State != core.WorkflowPaused
}

// noticeDue compares the model before and after an update, and plans the
// notice for what changed.
func (m *model) noticeDue(before *model) tea.Cmd {
	if m.notify.channel == "" {
		return nil
	}
	if q := m.question; q != nil && (before.question == nil || before.question.approvalID != q.approvalID) {
		return m.planNotice(noticeMsg{kind: noticeAsk, asked: q.approvalID}, 0)
	}
	was, is := before.atWork(), m.atWork()
	if !was && is && !m.running {
		m.notify.turnEnd = turnEndedWell // startTurn does it for turns
	}
	if !was || is || m.notify.turnEnd == turnStopped {
		return nil
	}
	failed := m.notify.turnEnd == turnFailed ||
		before.flowRunning() && m.flow != nil && m.flow.run != nil && m.flow.run.State == core.WorkflowFailed
	if failed {
		return m.planNotice(noticeMsg{kind: noticeFailed, turn: m.turn}, 0)
	}
	return m.planNotice(noticeMsg{kind: noticeDone, turn: m.turn}, settleTime)
}

func (m *model) planNotice(msg noticeMsg, wait time.Duration) tea.Cmd {
	switch m.notify.focus {
	case focusHere:
		return nil
	case focusUnknown:
		wait = max(wait, awayAfter-time.Since(m.notify.lastKey))
	}
	if wait <= 0 {
		return func() tea.Msg { return msg }
	}
	return tea.Tick(wait, func(time.Time) tea.Msg { return msg })
}

func (m *model) sendNotice(msg noticeMsg) tea.Cmd {
	due := msg.turn == m.turn && !m.atWork()
	if msg.kind == noticeAsk {
		due = m.question != nil && m.question.approvalID == msg.asked
	}
	if !due || m.notify.sent[msg.kind] || !m.notify.away() {
		return nil
	}
	seq := m.notify.sequence(msg.kind.text(m.projectFolder()) + m.noticePreview(msg.kind))
	if seq == "" {
		return nil
	}
	m.notify.sent[msg.kind] = true
	out := m.opts.Out
	return func() tea.Msg {
		_, _ = io.WriteString(out, seq) // one write, so it cannot split a frame
		return nil
	}
}

func (m *model) projectFolder() string {
	if m.opts.Workspace != "" {
		return m.opts.Workspace
	}
	return m.opts.headerDir
}
