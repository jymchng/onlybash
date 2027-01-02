package main

// /cd (internal/tui/cd_cmd.go): the client ends and starts again in the other
// folder, on the same conversation and with the same flags.

import (
	"bytes"
	"flag"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/startedby"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/tui"
)

// chatMove is what one start of the client has to do with /cd.
type chatMove struct {
	from *tui.MovedError // the client before it; nil for the first
	next *tui.MovedError // where this one goes on
	args []string        // for the start there
	// command is that of the start there, "" for root. back is how the
	// conversation that was left is opened again.
	command string
	back    *tui.Place
	held    *heldWriter // its messages before the screen is drawn
	ran     bool
}

// heldWriter keeps what is written until open.
type heldWriter struct {
	w    io.Writer
	buf  bytes.Buffer
	open bool
}

func (h *heldWriter) Write(p []byte) (int, error) {
	if h.open {
		return h.w.Write(p)
	}
	return h.buf.Write(p)
}

// fill sets the client's options for /cd.
func (mv *chatMove) fill(o *tui.Options) {
	o.AskToMove, o.NewProgram = askToMove, newProgram
	if mv.from == nil || mv.from.Attach {
		return
	}
	if o.CameFrom = mv.from; mv.from.Open {
		return // another conversation, with a name of its own
	}
	if o.SessionTitle == "" {
		o.SessionTitle, o.TitleAuto = mv.from.Title, mv.from.TitleAuto
	}
	o.Attached = o.Attached || mv.from.Attached
}

func (mv *chatMove) started() {
	mv.ran = true
	if mv.held != nil {
		mv.held.open = true
	}
}

// withMoves runs the client, and again in each folder /cd names. When it does
// not start there, it goes on in the folder it came from.
func withMoves(command string, args []string, stdout, stderr io.Writer) int {
	mv := &chatMove{}
	startedProgram()
	var ends []func() // of a trust that is for one session
	finish := func() {
		for _, done := range ends {
			done()
		}
		ends = nil
	}
	defer finish()
	code := openChat(command, args, stdout, stderr, mv)
	for mv.next != nil {
		from, next, command := mv.next, mv.args, firstNonEmptyStr(mv.command, "root")
		backTo := tui.Place{Command: "root", Args: next}
		if mv.back != nil {
			backTo = *mv.back
		}
		config.UseFlag(nil) // the next one says its own
		if from.Done != nil {
			ends = append(ends, from.Done)
		}
		if from.Restart && newProgram() {
			finish() // the next program asks again
			config.LeaveFolder()
			code, err := becomeProgram(startedProgram().now(), next)
			if err == nil {
				return code
			}
			from.Problem = err.Error()
		}
		back, err := os.Getwd()
		if err == nil && from.Dir != "" {
			err = enterFolder(from.Dir)
		}
		if err == nil && from.Attach { // onlybash attach, in the session's folder
			mv = &chatMove{from: from}
			code = openChat(command, next, stdout, stderr, mv)
			continue
		}
		if err == nil {
			mv = &chatMove{from: from, held: &heldWriter{w: stderr}}
			if code = openChat(command, next, stdout, mv.held, mv); mv.ran {
				continue
			}
			from.Problem = strings.TrimSpace(mv.held.buf.String())
			err = enterFolder(back)
		} else {
			from.Problem = err.Error()
			err = nil
		}
		if err != nil {
			return fail(stderr, err)
		}
		mv = &chatMove{from: from}
		code = openChat(backTo.Command, backTo.Args, stdout, stderr, mv)
	}
	return code
}

// enterFolder makes dir the folder this process works in, and forgets what
// was read for the one before.
func enterFolder(dir string) error {
	if err := os.Chdir(dir); err != nil {
		return err
	}
	_ = os.Setenv("PWD", dir)
	config.LeaveFolder()
	loadedConfig = sync.OnceValue(readConfig)
	return nil
}

// movedFlags are the flags' values as they were read at the first start: a
// file named by one may have changed, or be relative to the old folder.
type movedFlags struct {
	startDir                         string
	settings, mcpConfig, agents      string
	systemPrompt, appendSystemPrompt string
	pluginDirs                       []string
}

// notMoved are the flags that say how the conversation began, those it has its
// own value for, and those movedArgs adds with the value they have now.
var notMoved = strings.Fields("c continue r resume from-pr fork-session session-id n name w worktree workspace cwd all server token model provider agent permission-mode dangerously-skip-permissions effort add-dir plugin-dir plugin-url allowed-tools allowedTools disallowed-tools disallowedTools settings mcp-config agents system-prompt system-prompt-file append-system-prompt append-system-prompt-file debug-file")

//go:noinline
func addFlag(args []string, name, value string) []string {
	if value == "" {
		return args
	}
	return append(args, "--"+name+"="+value)
}

// movedArgs are the arguments for the start in the folder e names. Flags that
// are not known here go along as they are.
func movedArgs(fs *flag.FlagSet, e *tui.MovedError, v movedFlags) []string {
	goal := flag.NewFlagSet("", flag.ContinueOnError)
	(&goalFlowFlags{}).register(goal)
	args := []string{"--server="} // the conversation is in the per-user daemon, whatever the folder's settings say
	add := func(name, value string) { args = addFlag(args, name, value) }
	if e.Kept != nil {
		args = movedKept(args, &v, e.Kept)
	}
	fs.Visit(func(f *flag.Flag) {
		if slices.Contains(notMoved, f.Name) || e.Kept != nil && slices.Contains(keptAsFlag, f.Name) {
			return
		}
		if goal.Lookup(f.Name) == nil || e.Resumed {
			args = append(args, "--"+f.Name+"="+f.Value.String())
		}
	})
	add("settings", v.settings)
	if v.mcpConfig != "" {
		add("mcp-config", `{"mcpServers":`+v.mcpConfig+`}`)
	}
	add("agents", v.agents)
	add("system-prompt", v.systemPrompt)
	add("append-system-prompt", v.appendSystemPrompt)
	if e.DebugLog != "" && !filepath.IsAbs(e.DebugLog) {
		e.DebugLog = filepath.Join(v.startDir, e.DebugLog)
	}
	add("debug-file", e.DebugLog)
	if level, _ := readEffort(e.Effort); level != "" {
		add("effort", level)
	}
	each := func(name string, values []string) {
		for _, x := range values {
			add(name, x)
		}
	}
	folders := func(dirs []string) (out []string) { // one that is gone would stop the start
		for _, d := range dirs {
			if fi, err := os.Stat(d); err == nil && fi.IsDir() && !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
		return out
	}
	each("add-dir", folders(e.AddDirs))
	each("plugin-dir", folders(v.pluginDirs))
	each("allowed-tools", e.AllowedTools)
	each("disallowed-tools", e.Denied)
	switch {
	case e.SessionID == "":
	case e.NewSession:
		add("session-id", e.SessionID)
	default:
		args = append(args, "--resume", e.SessionID)
	}
	if e.Resumed && e.Prompt != "" {
		args = append(args, "--", e.Prompt)
	}
	return args
}

// askToMove asks what a start in dir would ask. A no is a no to going there.
func askToMove(dir string, in io.Reader, w io.Writer) (ok bool, done func(), err error) {
	q, err := config.AskAboutFolder(dir)
	if err != nil {
		return false, nil, err
	}
	due := q != nil && !q.Trusted && !q.Refused
	if in = personsInput(in); due && in != nil && startedby.Agent() {
		in = nil
	}
	if in == nil {
		if due {
			return false, nil, nil
		}
		var asked bytes.Buffer
		askAboutImports(dir, false, personAt(strings.NewReader(""), ""), &asked, io.Discard)
		return asked.Len() == 0, nil, nil
	}
	w = termtext.Terminal(w)
	p := personAt(in, "No, stay in the folder I am in")
	if due {
		if !p.dialog(w) {
			showFolder(q, p.words(), w)
		}
		if askFolder(q, p, w, w) != folderYes {
			return false, nil, nil
		}
		if q.Session {
			done = func() { _ = config.ForgetFolder(dir) }
		}
	}
	if !askAboutImports(dir, false, p, w, w) {
		if done != nil {
			done()
		}
		return false, nil, nil
	}
	return true, done, nil
}

// opened sets the start of what e opens, and how the conversation it leaves is
// opened again. command and args are those of this start.
func (mv *chatMove) opened(e *tui.MovedError, command string, args []string, fs *flag.FlagSet, cf commonFlags, host string, moved func(*tui.MovedError) []string) {
	dir, _ := os.Getwd()
	if e.DebugLog != "" && !filepath.IsAbs(e.DebugLog) {
		e.DebugLog = filepath.Join(dir, e.DebugLog)
	}
	attach := func(id string) *tui.Place {
		// Only how the screen and the server are reached: the rest is the session's.
		a := []string{"--server=" + cf.server}
		if cf.server != "" && flagVisited(fs, "token") {
			a = append(a, "--token="+cf.token)
		}
		if f := fs.Lookup("ax-screen-reader"); f != nil && flagVisited(fs, f.Name) {
			a = append(a, "--"+f.Name+"="+f.Value.String())
		}
		return &tui.Place{Command: "attach", Args: append(a, attachTo(host, id)), Dir: dir}
	}
	switch {
	case command == "agents":
		mv.back = &tui.Place{Command: command, Args: args, Dir: dir}
	case e.Fresh:
		old := *e
		old.Open, old.NewSession = false, e.SessionID != ""
		mv.back = &tui.Place{Command: "root", Args: moved(&old), Dir: dir}
	default:
		mv.back = attach(e.SessionID)
		mv.back.Session = e.SessionID
	}
	if e.Visits.Home == nil {
		e.Visits.Home = mv.back
	}
	mv.command, mv.args = e.To.Command, e.To.Args
	if e.To.Session != "" {
		mv.args = attach(e.To.Session).Args
	}
}

// attachTo is what attach takes for session id of host, "" for this computer.
func attachTo(host, id string) string {
	if host == "" {
		return id
	}
	return host + ":" + id
}
