package tui

// Opening another session from the agents hub or /tasks (card #544). As in
// Claude Code the terminal goes over to it: this client ends and the next one
// starts on that session, in its folder, the way `onlybash attach` does. The
// conversation left goes on in the background. Everything the next one goes by
// (mode, flags, model, rules, trust) is read anew for the session opened; only
// what this terminal was started with that takes something away goes along.

import (
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Place is where the command line can start a client again.
type Place struct {
	Command string // "attach", "root" for a conversation without a message, "agents" for the hub
	Args    []string
	Dir     string
	Session string // of "attach"
}

// Visits go from client to client while one terminal opens sessions.
type Visits struct {
	// Home is what the terminal began with: esc in the hub returns there. Nil
	// while it is the conversation on the screen.
	Home  *Place
	typed map[string]*typedHere
	said  map[string]bool // the sessions that VisitNote spoke of
}

// typedHere is what was typed in a conversation and not sent.
type typedHere struct {
	title, named              string
	queued                    []string
	used                      bool
	startSource, pendingTitle string
	pastes                    map[int]string
	pasteSeq                  int
	pictures                  map[int][]byte
	pictureSeq                int
	sendMarks                 map[string]markedFile
	entries                   []historyEntry
	pasteHead, pasteTail      []string
	value                     string
	cursor                    int
	stashedDraft              []string
	stashedShell, shell       bool
	stashCursor               int
}

// Opening reads, before this client ends, where a session works, and refuses
// one that this terminal's flags cannot hold for.
type Opening func(ctx context.Context, c *client.Client, sessionID string, own *OwnFlags) (dir string, err error)

func (m *model) visits() *Visits {
	if e := m.opts.CameFrom; e != nil && e.Visits != nil {
		return e.Visits
	}
	return nil
}

// home is where esc in the hub returns to, nil while that is on the screen.
func (m *model) home() *Place {
	v := m.visits()
	if v == nil || v.Home == nil || !m.opts.Attached || v.Home.Session != "" && v.Home.Session == m.sessionID {
		return nil
	}
	return v.Home
}

// terminalFlags are this terminal's own, whichever conversation it shows.
func (m *model) terminalFlags() *OwnFlags {
	if own := m.opts.kept().Own; own != nil {
		return own
	}
	own := m.opts.ownNow()
	return &own
}

type openReadyMsg struct {
	to  *Place
	err error
	own *OwnFlags
}

type openAnswerMsg struct {
	to  *Place
	cd  cdAnswerMsg
	own *OwnFlags
}

type openLeftMsg struct {
	openAnswerMsg
	err error
}

// openSession goes over to session id.
func (m *model) openSession(id string) tea.Cmd {
	return m.goTo(&Place{Command: "attach", Session: id})
}

// goHome goes back to what the terminal began with.
func (m *model) goHome() tea.Cmd { return m.goTo(m.home()) }

func (m *model) goTo(to *Place) tea.Cmd {
	c, look := m.opts.Client, m.opts.Opening
	switch {
	case m.moving:
		return nil
	case c == nil || look == nil:
		return m.notOpened(i18n.T("Sessions open in OnlyBash's own terminal client only."))
	case m.shellRunning:
		return m.notOpened(i18n.T("A ! command runs here. Wait for it, or stop it with esc, then open the other session."))
	case m.compacting:
		return m.notOpened(i18n.T("The conversation is being summarised. Open the other session when that is done."))
	}
	m.moving = true // nothing is sent from the queue meanwhile
	own := m.terminalFlags()
	if to.Session == "" {
		return func() tea.Msg { return openReadyMsg{to: to, own: own} }
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		dir, err := look(ctx, c, to.Session, own)
		next := *to
		next.Dir = dir
		return openReadyMsg{to: &next, err: err, own: own}
	}
}

// notOpened stays, and says why where the person looks.
func (m *model) notOpened(why string) tea.Cmd {
	m.moving = false
	why = i18n.T("Not opened: ") + termtext.Printable(why)
	if m.overlay != nil {
		m.overlay.failed = why
	} else {
		m.history = append(m.history, m.errorLine(why))
	}
	if m.canDrainQueue() {
		return func() tea.Msg { return advanceQueue{} }
	}
	return nil
}

// applyOpenReady asks about the folder before anything of it is read.
func (m *model) applyOpenReady(msg openReadyMsg) tea.Cmd {
	if msg.err != nil {
		if v := m.visits(); v != nil && v.Home != nil && v.Home.Session == msg.to.Session && client.IsNotFound(msg.err) {
			v.Home = nil // it was deleted: esc closes the hub from now on
		}
		return m.notOpened(m.errText(msg.err, ""))
	}
	answer := openAnswerMsg{to: msg.to, own: msg.own, cd: cdAnswerMsg{dir: msg.to.Dir, ok: true}}
	if msg.to.Dir == "" { // on another computer
		return m.leaveBehind(answer)
	}
	if fi, err := os.Stat(msg.to.Dir); err != nil || !fi.IsDir() {
		return m.notOpened(i18n.F("its folder %s is not there any more", termtext.Printable(msg.to.Dir)))
	}
	if m.opts.AskToMove == nil {
		return m.leaveBehind(answer)
	}
	if answer.cd.ok, answer.cd.done, answer.cd.err = m.opts.AskToMove(msg.to.Dir, nil, io.Discard); answer.cd.ok || answer.cd.err != nil {
		return m.applyOpenAnswer(answer)
	}
	q := &cdQuestion{ask: m.opts.AskToMove, msg: &answer.cd}
	return tea.Exec(q, func(err error) tea.Msg {
		if err != nil {
			answer.cd.ok, answer.cd.err = false, err
		}
		return answer
	})
}

func (m *model) applyOpenAnswer(msg openAnswerMsg) tea.Cmd {
	switch {
	case msg.cd.err != nil:
		return m.notOpened(m.errText(msg.cd.err, ""))
	case !msg.cd.ok:
		return m.notOpened(i18n.F("you did not trust %s.", termtext.Printable(msg.to.Dir)))
	}
	return m.leaveBehind(msg)
}

// leaveBehind puts the conversation on the screen into the background, with
// the flags and the mode it has. That it is there comes last: when the server
// is lost before, nothing has moved.
func (m *model) leaveBehind(msg openAnswerMsg) tea.Cmd {
	c, id, o := m.opts.Client, m.sessionID, &m.opts
	if id == "" || o.Attached || o.NewSession && !m.used {
		return func() tea.Msg { return openLeftMsg{openAnswerMsg: msg} }
	}
	flags, mode, limits := taskMetadata(o), string(o.Permission), m.hasLimits()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var err error
		if limits {
			err = c.Opened(ctx, id, flags)
		}
		if err == nil && mode != "" {
			err = c.SetPermissionMode(ctx, id, mode)
		}
		if err == nil {
			err = c.SetSessionBackground(ctx, id, true, "")
		}
		if err != nil {
			err = errs.Errorf("%s: %w", i18n.T("this conversation could not be put into the background"), err)
		}
		return openLeftMsg{openAnswerMsg: msg, err: err}
	}
}

func (m *model) applyOpenLeft(msg openLeftMsg) tea.Cmd {
	if msg.err != nil {
		if msg.cd.done != nil {
			msg.cd.done()
		}
		return m.notOpened(m.errText(msg.err, ""))
	}
	v := m.visits()
	if v == nil {
		v = &Visits{}
	}
	if !m.opts.Attached || v.Home == nil {
		v.Home = nil // the command line says how this one is opened again
	}
	e := &MovedError{Dir: msg.to.Dir, Done: msg.cd.done}
	m.leaveFor(e)
	e.Open, e.To, e.Visits, e.Own = true, msg.to, v, msg.own
	e.Fresh, e.Verbose = m.sessionID == "" || m.opts.NewSession && !m.used, m.opts.Verbose
	return tea.Quit
}

// keepUnsent remembers what was typed here and not sent, for when this
// terminal comes back.
func (m *model) keepUnsent(v *Visits) {
	k := &typedHere{title: firstNonEmptyStr(m.opts.SessionTitle, m.pendingTitle, m.sessionID), queued: m.queued, used: m.used, startSource: m.startSource, pendingTitle: m.pendingTitle,
		pastes: m.pastes, pasteSeq: m.pasteSeq, pictures: m.pictures, pictureSeq: m.pictureSeq, sendMarks: m.sendMarks, entries: m.typedHere().entries,
		pasteHead: m.pasteHead, pasteTail: m.pasteTail, value: m.input.Value(), cursor: m.input.Position(),
		stashedDraft: m.stashedDraft, stashedShell: m.stashedShell, stashCursor: m.stashCursor, shell: m.shellMode}
	k.named = m.opts.SessionTitle
	if v.typed == nil {
		v.typed = map[string]*typedHere{}
	}
	delete(v.typed, m.sessionID)
	if len(k.queued) > 0 || k.value != "" || len(k.pasteHead)+len(k.pasteTail) > 0 || k.stashedDraft != nil || m.sessionID == "" {
		v.typed[m.sessionID] = k
	}
}

// takeUnsent gives back what keepUnsent kept.
func (m *model) takeUnsent(k *typedHere) {
	m.queued, m.used, m.startSource, m.pendingTitle = k.queued, k.used, k.startSource, k.pendingTitle
	m.pastes, m.pasteSeq, m.pictures, m.pictureSeq, m.sendMarks = k.pastes, k.pasteSeq, k.pictures, k.pictureSeq, k.sendMarks
	m.typed = &typedHistory{conv: m.conv, entries: k.entries}
	m.loadPrompts() // with the numbers of these pastes
	m.pasteHead, m.pasteTail = k.pasteHead, k.pasteTail
	m.input.SetValue(k.value)
	m.input.SetCursor(k.cursor)
	m.stashedDraft, m.stashedShell, m.stashCursor, m.shellMode = k.stashedDraft, k.stashedShell, k.stashCursor, k.shell
	m.queuePlaceholder()
}

// arriveOpened is arrive for a session that was opened.
func (m *model) arriveOpened(e *MovedError) {
	if e.Problem != "" {
		m.notOpened(e.Problem)
	}
	if k := e.Visits.typed[m.sessionID]; k != nil {
		delete(e.Visits.typed, m.sessionID)
		if m.takeUnsent(k); m.sessionID == "" && m.opts.SessionTitle == "" {
			m.opts.SessionTitle = k.named
		}
	}
}

// waitsElsewhere names what waits to be sent in the other conversations of
// this terminal: it is only here.
func (m *model) waitsElsewhere() (out []string) {
	v := m.visits()
	if v == nil {
		return nil
	}
	for id, k := range v.typed {
		if n := len(k.queued); n > 0 && id != m.sessionID {
			out = append(out, i18n.N(n, "%d queued message will not be sent", "%d queued messages will not be sent")+" · "+cleanTitle(k.title))
		}
	}
	return out
}

// ownNow are the flags that o has now, as a terminal's own.
func (o *Options) ownNow() OwnFlags {
	return OwnFlags{Flags: o.Flags(), Settings: config.FlagInUse(), AllowBypass: o.AllowBypass, NoAuto: o.NoAuto}
}

// RefusesMode says whether the terminal's own --settings forbid mode: an open
// session in it would have to leave it for everybody.
func (own *OwnFlags) RefusesMode(mode core.PermissionMode) bool {
	if own == nil || own.Settings == nil || own.Settings.Permissions == nil {
		return false
	}
	p := own.Settings.Permissions
	return mode == core.PermBypass && p.DisableBypassPermissionsMode == "disable" || mode == core.PermAuto && p.DisableAutoMode == "disable"
}

// VisitNote says, once for a session, what of this terminal's own flags holds
// for the prompts sent from here. kept are the flags they go with.
func VisitNote(kept map[string]string, from *MovedError, session string) string {
	if kept[core.MetaNarrowed] == "" || from.Visits == nil || from.Visits.said[session] {
		return ""
	}
	if from.Visits.said == nil {
		from.Visits.said = map[string]bool{}
	}
	from.Visits.said[session] = true
	var names []string
	for _, f := range keptFlags {
		if !slices.Contains([]string{"allowed_tools", "add_dirs", "plugin_dirs", "fallback_model", "agents", "system_prompt", "append_system_prompt", "mcp_config"}, f[0]) && from.Own.Flags[f[0]] != "" {
			names = append(names, f[1])
		}
	}
	return i18n.F("What you send from here also goes by the flags this terminal was started with: %s. The session itself does not keep them.", strings.Join(names, ", "))
}
