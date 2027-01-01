package tui

// /cd PATH, after Claude Code's documentation: the conversation goes on in
// another folder. What applies there (the trust question, settings, rules,
// hooks, MCP servers, instructions, skills) is all read when a client starts,
// so this one ends and cmd/onlybash starts the next in that folder, on the
// same conversation.

import (
	"cmp"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/termtext"
)

// MovedError is what Run returns when /cd moves the conversation on. The
// client started for it gets it as Options.CameFrom.
type MovedError struct {
	Dir          string
	SessionID    string // "" before the first prompt
	Attached     bool   // it goes on without this terminal
	NewSession   bool   // SessionID names a session that is still to be created
	Title        string
	TitleAuto    bool
	Permission   core.PermissionMode
	Effort       string
	AddDirs      []string // --add-dir and /add-dir, not those of the settings
	AllowedTools []string
	Denied       []string          // --disallowedTools
	Kept         map[string]string // all flags, of a conversation that keeps its own
	Own          *OwnFlags         // the terminal's then
	DebugLog     string
	Done         func() // ends a trust that is for one session
	Problem      string // why it did not start in Dir: this is the way back
	Resumed      bool   // by /resume or --resume: SessionID is another conversation than the one before
	Named        bool   // the person named it, and did not pick it from the list
	Prompt       string // to send there
	Restart      bool   // by /restart, in the same folder
	Verbose      bool
	Visits       *Visits // of a terminal that opened sessions (switch.go)
	Open         bool    // To is opened, and SessionID is left
	To           *Place
	Attach       bool // onlybash attach went to the session's folder
	Fresh        bool // what is left had no message yet: it is in this terminal only

	from *model
}

// Quit is the conversation that was on the screen when the person quit.
type Quit struct {
	SessionID string
	Named     bool // by the person
	Worktree  *core.SessionWorktree
	Turned    bool   // there is a conversation to come back to
	GoesOn    string // what the daemon still does for it
}

func (e *MovedError) Error() string { return "the conversation goes on in " + e.Dir }

type cdAnswerMsg struct {
	command, dir string
	resume       string // the conversation to open there; "" is this one
	ok           bool
	done         func()
	err          error
}

// cdQuestion asks whether the person trusts dir, with the terminal to itself.
type cdQuestion struct {
	ask func(dir string, in io.Reader, w io.Writer) (bool, func(), error)
	msg *cdAnswerMsg
	in  io.Reader
	out io.Writer
}

func (q *cdQuestion) SetStdin(r io.Reader) { q.in = r }
func (q *cdQuestion) SetStdout(io.Writer)  { q.out = os.Stdout } // the program's own may be muted (onTerminal)
func (q *cdQuestion) SetStderr(io.Writer)  {}
func (q *cdQuestion) Run() error {
	q.msg.ok, q.msg.done, q.msg.err = q.ask(q.msg.dir, q.in, q.out)
	return nil
}

func (m *model) cdCommand(args string) tea.Cmd {
	command := strings.TrimSpace("/cd " + args)
	say := func(text string) tea.Cmd {
		m.sessionReply(command, text, true)
		return nil
	}
	cwd, err := os.Getwd()
	switch {
	case err != nil:
		return say(m.errText(err, command))
	case m.opts.RemoteServer:
		return say(i18n.T("This session runs on another server, which has folders of its own."))
	case m.viewedEntry() != nil:
		return say(i18n.T("/cd moves the conversation this terminal was started with; esc returns to it."))
	case m.opts.AskToMove == nil:
		return say(i18n.T("/cd needs OnlyBash's own terminal client."))
	case m.flow.active():
		return say(i18n.T("goal-max works in this folder. Let it finish, or cancel it first."))
	case strings.TrimSpace(args) == "":
		return say(i18n.T("Usage: /cd <path>. This is ") + termtext.Printable(cwd))
	}
	dir, err := cdTarget(args)
	if err != nil {
		return say(termtext.Printable(err.Error()))
	}
	here, err1 := os.Stat(cwd)
	there, err2 := os.Stat(dir)
	if err1 == nil && err2 == nil && os.SameFile(here, there) {
		m.sessionReply(command, i18n.F("The conversation is in %s already.", termtext.Printable(cwd)), false)
		return nil
	}
	return m.moveTo(command, dir, "")
}

// moveTo leaves for dir, with the conversation resume or with this one, when
// the rules and the person allow it.
func (m *model) moveTo(command, dir, resume string) tea.Cmd {
	say := func(text string) tea.Cmd {
		m.sessionReply(command, text, true)
		return nil
	}
	cwd, err := os.Getwd()
	if resume != "" && m.running {
		return say(i18n.T("Wait for the turn to finish before switching conversations."))
	}
	if err != nil || m.opts.AskToMove == nil {
		return say(CopyResume(dir, resume))
	}
	rules, err := config.ReadTaskPermissions(cwd, m.ruleSources())
	if err != nil {
		return say(i18n.T("Not moved: the rules for Cd cannot be read. ") + m.errText(err, command))
	}
	allow := rules.Allow
	if !rules.ManagedRulesOnly {
		allow = slices.Concat(allow, m.opts.AllowedTools)
	}
	if why := runtime.RefusesCd(allow, slices.Concat(rules.Deny, m.opts.DisallowedTools), dir, cwd); why != "" {
		return say(i18n.F("Not moved to %s: %s.", termtext.Printable(dir), termtext.Printable(why)))
	}
	m.moving = true // what is queued waits for the new folder, or for a no
	msg := &cdAnswerMsg{command: command, dir: dir, resume: resume}
	if msg.ok, msg.done, msg.err = m.opts.AskToMove(dir, nil, io.Discard); msg.ok || msg.err != nil {
		return m.applyCd(msg)
	}
	return tea.Exec(&cdQuestion{ask: m.opts.AskToMove, msg: msg}, func(err error) tea.Msg {
		if err != nil {
			msg.ok, msg.err = false, err
		}
		return msg
	})
}

const cdPrefix = "/cd "

// cdTargets are the folders that go on from what is typed after /cd.
func (m *model) cdTargets(typed string) (out []mention) {
	c := m.mentionCache
	if m.opts.RemoteServer || strings.ContainsAny(typed, "\n\"'") {
		return nil
	}
	if c.n == cdRows && c.query == typed {
		return c.rows
	}
	at := strings.LastIndexByte(filepath.ToSlash(typed), '/') + 1
	from, name := typed[:at], strings.ToLower(typed[at:])
	dir, err := cdTarget(cmp.Or(from, "."))
	if err == nil {
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			n := f.Name()
			if !strings.HasPrefix(strings.ToLower(n), name) || n[0] == '.' && name == "" || termtext.Printable(n) != n || len(out) == mentionFileRows {
				continue
			}
			if _, err := cdTarget(filepath.Join(dir, n)); err == nil {
				out = append(out, mention{Token: from + n + "/", Description: i18n.T("folder"), Kind: "cd"})
			}
		}
	}
	c.query, c.n, c.rows = typed, cdRows, out
	return out
}

// cdRows marks the rows of the mentionCache as those of cdTargets.
const cdRows = -2

// cdTarget is the folder a typed path means.
func cdTarget(path string) (string, error) {
	path = strings.TrimSpace(path)
	if n := len(path); n >= 2 && (path[0] == '"' || path[0] == '\'') && path[n-1] == path[0] {
		path = path[1 : n-1]
	}
	if rest, ok := strings.CutPrefix(path, "~"); ok && (rest == "" || os.IsPathSeparator(rest[0]) || rest[0] == '/') {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = home + rest
	}
	dir, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if fi, err := os.Stat(dir); err != nil {
		return "", errors.New(i18n.F("There is no folder %s", dir))
	} else if !fi.IsDir() {
		return "", errors.New(i18n.F("%s is not a folder", dir))
	}
	return dir, nil
}

// applyCd leaves for the new folder, or stays after a no.
func (m *model) applyCd(msg *cdAnswerMsg) tea.Cmd {
	if !msg.ok || msg.err != nil {
		m.moving = false
		text := i18n.F("Not moved: you did not trust %s.", termtext.Printable(msg.dir))
		if msg.err != nil {
			text = i18n.T("Not moved. ") + m.errText(msg.err, msg.command)
		}
		m.sessionReply(msg.command, text, true)
		if m.canDrainQueue() {
			return func() tea.Msg { return advanceQueue{} }
		}
		return nil
	}
	if msg.resume != "" {
		m.takeFlags(nil)
	}
	m.leaveFor(&MovedError{Dir: msg.dir, Done: msg.done})
	if msg.resume != "" {
		e := m.moved
		e.SessionID, e.Attached, e.NewSession, e.Title, e.TitleAuto, e.Resumed = msg.resume, false, false, "", false, true
	}
	return tea.Quit
}

// arrive takes over from the client that ran before /cd what is not in the
// conversation: what was typed and not sent, and how it is to end.
func (m *model) arrive(e *MovedError) {
	if e.Open {
		m.arriveOpened(e)
		return
	}
	text := i18n.F("Now in %s. The settings, rules, hooks, MCP servers, instructions and skills of this folder apply.", termtext.Printable(e.Dir))
	if e.Problem != "" {
		text = i18n.T("Not moved: ") + e.Problem
	}
	command := "/cd " + termtext.Printable(e.Dir)
	if e.Resumed {
		command = "/resume in " + termtext.Printable(e.Dir)
	} else if e.Restart {
		command, text = "/restart", i18n.T("Started again. The settings, rules, hooks, MCP servers, instructions and skills are read anew.")
		if e.Problem != "" {
			text = i18n.T("The new version did not start: ") + e.Problem
		}
	}
	m.sessionReply(command, text, e.Problem != "")
	old := e.from
	if old == nil || e.Resumed {
		return // another conversation, with a draft of its own
	}
	m.queued, m.used, m.startSource, m.pendingTitle = old.queued, old.used, old.startSource, old.pendingTitle
	m.pastes, m.pasteSeq, m.pictures, m.pictureSeq, m.sendMarks = old.pastes, old.pasteSeq, old.pictures, old.pictureSeq, old.sendMarks
	m.typed = &typedHistory{conv: m.conv, entries: old.typedHere().entries}
	m.loadPrompts() // with the numbers of these pastes
	m.pasteHead, m.pasteTail = old.pasteHead, old.pasteTail
	m.input.SetValue(old.input.Value())
	m.input.SetCursor(old.input.Position())
	m.stashedDraft, m.stashedShell, m.stashCursor = old.stashedDraft, old.stashedShell, old.stashCursor
	m.queuePlaceholder()
}

// changesPlace reports whether what is typed after text is not for the turn
// that runs: it belongs to a new conversation, or to another folder.
func (m *model) changesPlace(text string) bool {
	name, _, ok := m.slashLine(text)
	return m.isClear(text) || ok && (name == "/cd" || fullCommandName(name) == "/restart") && !hasCommand(m.skillCmds, name)
}
