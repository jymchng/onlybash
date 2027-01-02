package tui

// Shell mode, after Claude Code's "! <command>" (research/claude-code-agent-
// ux/screenshots/cc-43-shell-mode): "!" typed on an empty prompt turns the
// prompt glyph into a magenta "!" and the footer into "! for shell mode".
// Enter runs the line in the user's shell, in the client's working
// directory, echoes it as "! cmd" with a ⎿ block of its output, then hands
// the command and its output to the model as the next turn, so the
// conversation knows what was run.
//
// The command runs on the user's machine with the user's own permissions,
// exactly as if typed in their terminal: it is the user acting, not the
// agent, so no sandbox or approval applies.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	goruntime "runtime"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/shell"
)

// shellPrompt is the prompt glyph in shell mode.
const shellPrompt = "! "

// shellBlockLines bounds the output lines shown under "! cmd".
const shellBlockLines = 30

// shellContextBytes bounds the output handed to the model.
const shellContextBytes = 30000

// shellDoneMsg reports a finished shell-mode command.
type shellDoneMsg struct {
	_        [0]func()
	command  string
	stdout   string
	stderr   string
	exitCode int
	err      error // the command could not be started
	stopped  bool  // by the person: the output is what there was so far
}

// enterShellMode switches the prompt to shell mode.
func (m *model) enterShellMode() {
	m.shellMode = true
	m.input.Prompt = shellPrompt
	m.input.PromptStyle = m.styles.accent.lipgloss()
	m.menuOpen = false
	m.mentionOpen = false
}

// leaveShellMode restores the normal prompt.
func (m *model) leaveShellMode() {
	m.shellMode = false
	m.input.Prompt = "❯ "
	m.input.PromptStyle = m.styles.body.lipgloss()
}

// userShell is the shell commands run in. want is defaultShell: "bash" or
// "powershell", and the other one where that is not installed. Unset it is
// $SHELL, else bash, else sh. On Windows it is the bash tool's shell: Git Bash
// sets $SHELL to a path only it can open.
func userShell(want string) string {
	bash := func() string {
		if goruntime.GOOS == "windows" {
			if p := shell.Path(); !shell.IsCmd(p) {
				return p
			}
			return ""
		}
		p, _ := exec.LookPath("bash")
		return p
	}
	if want == "powershell" {
		if p := shell.PowerShell(); p != "" {
			return p
		}
	}
	if s := os.Getenv("SHELL"); s != "" && want == "" && goruntime.GOOS != "windows" {
		return s
	}
	if p := bash(); p != "" {
		return p
	}
	if want == "bash" || goruntime.GOOS == "windows" {
		if p := shell.PowerShell(); p != "" {
			return p
		}
	}
	return shell.Path()
}

// shellBuffer can be read while the command writes.
type shellBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *shellBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *shellBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// runShell runs command in sh, a shell of userShell. ctx cancels it (esc, ctrl+c).
func runShell(ctx context.Context, sh, command, directory string) tea.Cmd {
	return func() tea.Msg {
		if why := shell.RefusesFolder(sh, directory); why != "" {
			return shellDoneMsg{command: command, err: errors.New(why)}
		}
		cmd := shell.Command(context.Background(), sh, command)
		cmd.Dir = directory
		cmd.Env = envvar.WithoutTelemetry(os.Environ())
		if s := config.FlagSettings(); s != nil && len(s.Env) > 0 {
			for name, value := range s.Env {
				cmd.Env = append(cmd.Env, name+"="+value)
			}
		}
		var stdout, stderr shellBuffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		cmd.Stdin = nil
		sandbox.KillAll(cmd) // a group of its own: esc would stop the shell and leave what it runs
		if goruntime.GOOS != "windows" {
			cmd.WaitDelay = 0 // "server &" may go on
		}
		done := shellDoneMsg{command: command}
		over, err := sandbox.Start(cmd)
		if err == nil {
			ended := make(chan error, 1)
			go func() { ended <- cmd.Wait(); over() }()
			select {
			case err = <-ended:
			case <-ctx.Done():
				done.stopped = true
				_ = sandbox.KillGroup(cmd.Process.Pid)
				select {
				case <-ended:
				case <-time.After(time.Second): // something left the group and holds the output open
				}
			}
		}
		done.stdout, done.stderr = stdout.String(), stderr.String()
		var exitErr *exec.ExitError
		switch {
		case err == nil:
		case errors.As(err, &exitErr):
			done.exitCode = exitErr.ExitCode()
		default:
			done.err = err
		}
		return done
	}
}

// startShell echoes "! cmd" and runs it.
func (m *model) startShell(command string) tea.Cmd {
	if host := m.host(); host != "" {
		return m.refuseShell(command, host)
	}
	m.shellAid.echo = RenderShellCommand(&m.opts, command)
	m.history = append(m.history, m.shellAid.echo)
	ctx, cancel := context.WithCancel(context.Background())
	m.shellCancel = cancel
	m.shellRunning = true
	run, over := runShell(ctx, userShell(m.opts.screen().DefaultShell), command, m.shellDir()), make(chan struct{})
	m.shellAid.over, m.shellAid.cut = over, false
	return func() tea.Msg {
		defer close(over)
		return run()
	}
}

// shellDir is where "!" commands run; "" is the client's own folder.
func (m *model) shellDir() string {
	if m.opts.Attached && !m.opts.RemoteServer {
		return projectDir(&m.opts)
	}
	return ""
}

// finishShell renders a command's output and, unless it was interrupted,
// hands it to the model, which answers it: the running turn, or a new one.
// With respondToBashCommands false it waits for the next prompt instead.
func (m *model) finishShell(msg shellDoneMsg) tea.Cmd {
	interrupted := !m.shellRunning
	m.shellRunning = false
	if m.shellCancel != nil {
		m.shellCancel()
		m.shellCancel = nil
	}
	if interrupted {
		return nil
	}
	if m.shellAid.cut && msg.stopped {
		m.showShellBlock(shellInterrupted(&m.opts))
		m.shellAid.hold(msg) // it goes with the message that follows
		return nil
	}
	input := shellTurnInput(msg)
	m.showShellBlock(shellBlock(&m.opts, msg, input, flowWidth))
	m.keepWhole(input, msg)
	if turnedOff(m.opts.screen().RespondToBashCommands) {
		m.shellAid.hold(msg)
		return nil
	}
	if m.opts.Client == nil {
		return nil
	}
	if m.running || m.compacting {
		m.shellAid.waiting = append(m.shellAid.waiting, shellPost{done: msg})
		return nil // finishUpdate goes on
	}
	m.shellAid.holdWaiting()
	m.startTurn()
	m.steerPending = len(m.queued) > 0 // what was typed meanwhile goes to this turn
	return m.submit(input)
}

// interruptShell stops a running shell-mode command.
func (m *model) interruptShell() {
	if m.shellCancel != nil {
		m.shellCancel()
		m.shellCancel = nil
	}
	m.shellRunning = false
	m.history = append(m.history, shellInterrupted(&m.opts))
}

func shellInterrupted(o *Options) string {
	return stylesFor(o).yellow.Render("  ⎿  "+i18n.T("Interrupted")) + "\n\n"
}

// cutShell stops the command that runs for what waits: the queue goes on when
// it has ended (finishShell), and the model gets its output so far.
func (m *model) cutShell() {
	if m.shellCancel != nil {
		m.shellAid.cut = true
		m.shellCancel()
	}
}

// RenderShellCommand renders the echoed "! cmd" line.
func RenderShellCommand(o *Options, command string) string {
	st := stylesFor(o)
	lines := strings.Split(strings.TrimRight(command, "\n"), "\n")
	var b textBuilder
	for i, l := range lines {
		if i == 0 {
			b.WriteString(st.accent.Render("!") + " " + l + "\n")
			continue
		}
		b.WriteString("  " + l + "\n")
	}
	return b.String()
}

// RenderShellOutput renders the ⎿ block under "! cmd": stdout, then stderr,
// as the reference interleaves them, "(No output)" when both are empty, and
// "… +N lines" past shellBlockLines. Lines are clipped to the width.
func RenderShellOutput(o *Options, d shellDoneMsg, width int) string {
	out, _ := shellOutput(o, d, max(10, min(width-5, previewCells)), shellBlockLines)
	return out
}

// wholeShellOutput leaves nothing out.
func wholeShellOutput(o *Options, d shellDoneMsg) string {
	out, _ := shellOutput(o, d, flowWidth, math.MaxInt)
	return strings.TrimSuffix(out, "\n")
}

// shellOutput is the block with at most limit lines of room cells, and how
// many it left out.
func shellOutput(o *Options, d shellDoneMsg, room, limit int) (string, int) {
	st := stylesFor(o)
	type line struct {
		text string
		err  bool
	}
	var lines []line
	for _, l := range splitOutput(d.stdout) {
		lines = append(lines, line{text: l})
	}
	for _, l := range splitOutput(d.stderr) {
		lines = append(lines, line{text: l, err: true})
	}
	if d.err != nil {
		lines = append(lines, line{text: "Error: " + d.err.Error(), err: true})
	}
	if len(lines) == 0 {
		lines = append(lines, line{text: "(No output)"})
		if d.exitCode != 0 {
			lines[0] = line{text: fmt.Sprintf("Error: Exit code %d", d.exitCode), err: true}
		}
	}
	more := 0
	if len(lines) > limit {
		more = len(lines) - limit
		lines = lines[:limit]
	}
	var b textBuilder
	for i, l := range lines {
		prefix := "     "
		if i == 0 {
			prefix = "  " + st.dim.Render("⎿ ") + " "
		}
		text := truncate(l.text, room)
		if l.err {
			text = st.red.Render(text)
		}
		b.WriteString(prefix + text + "\n")
	}
	if more > 0 {
		b.WriteString("     " + st.dim.Render(i18n.N(more, "… +%d line", "… +%d lines")) + "\n")
	}
	return b.String() + "\n", more
}

// shellBlock is a command's output in the conversation: input is what the
// model was told of it.
func shellBlock(o *Options, d shellDoneMsg, input string, width int) string {
	out, more := shellOutput(o, d, max(10, min(width-5, previewCells)), shellBlockLines)
	return cutBlock(o, input, out, more)
}

// splitOutput splits command output into lines, dropping the final newline.
func splitOutput(s string) []string {
	s = strings.TrimRight(s, "\n")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	out := strings.Split(s, "\n")
	for i, l := range out {
		out[i] = strings.TrimRight(l, "\r")
	}
	return out
}

const (
	shellTurnHead = core.ShellTurnHead
	shellCut      = "The user stopped this command before it ended. This is its output so far.\n"
)

// shellTurn reads back a shellTurnInput.
func shellTurn(input string) (d shellDoneMsg, ok bool) {
	rest, ok := strings.CutPrefix(input, shellTurnHead)
	if !ok {
		return d, false
	}
	part := func(tag string) (text string) {
		if inner, found := strings.CutPrefix(rest, "<"+tag+">"); found {
			if text, inner, found = strings.Cut(inner, "</"+tag+">\n"); found {
				rest = inner
				return text
			}
		}
		ok = false
		return ""
	}
	d.command, d.stdout, d.stderr = part("bash-input"), part("bash-stdout"), part("bash-stderr")
	_, _ = fmt.Sscanf(rest, "<bash-exit-code>%d", &d.exitCode)
	d.stopped = strings.HasPrefix(rest, shellCut)
	return d, ok
}

// renderShellTurn draws a shell-mode line of an earlier turn as it was shown
// then; "" for any other prompt.
func renderShellTurn(o *Options, input string, width int) string {
	d, ok := shellTurn(input)
	if !ok {
		if line, ok := debugTurn(input); ok {
			return RenderUserTurn(o, wrapPrompt(line, flowWidth))
		}
		return ""
	}
	if d.stopped {
		return RenderShellCommand(o, d.command) + shellInterrupted(o)
	}
	return RenderShellCommand(o, d.command) + shellBlock(o, d, input, width)
}

// typedPrompt is a turn's input as the person typed it, for lists.
func typedPrompt(input string) string {
	if rest, ok := strings.CutPrefix(input, shellTurnHead+core.ShellTurnCommand); ok {
		command, _, _ := strings.Cut(rest, core.ShellTurnEnd) // a list's text may be cut short
		return "!" + command
	}
	if line, ok := debugTurn(input); ok {
		return line
	}
	return input
}

// shellTurnInput is what the model receives for a shell-mode command: the
// command and its output in the tags Claude Code uses, bounded in size.
func shellTurnInput(d shellDoneMsg) string {
	clip := func(s string) string {
		if len(s) > shellContextBytes {
			return s[:shellContextBytes] + fmt.Sprintf("\n… (%d bytes truncated)", len(s)-shellContextBytes)
		}
		return s
	}
	stderr := d.stderr
	if d.err != nil {
		stderr += d.err.Error()
	}
	var b textBuilder
	b.WriteString(shellTurnHead)
	b.WriteString(core.ShellTurnCommand + d.command + core.ShellTurnEnd + "\n")
	b.WriteString("<bash-stdout>" + clip(strings.TrimRight(d.stdout, "\n")) + "</bash-stdout>\n")
	b.WriteString("<bash-stderr>" + clip(strings.TrimRight(stderr, "\n")) + "</bash-stderr>\n")
	if d.exitCode != 0 {
		fmt.Fprintf(&b, "<bash-exit-code>%d</bash-exit-code>\n", d.exitCode)
	}
	if d.stopped {
		b.WriteString(shellCut)
	}
	return b.String()
}

// handleShellKey enters shell mode on "!" at an empty prompt and leaves it
// on backspace at an empty prompt or esc. ok reports the key was consumed.
func (m *model) handleShellKey(key string) (tea.Cmd, bool) {
	if m.shellCompleteKey(key) {
		return nil, true
	}
	empty := m.input.Value() == "" && len(m.pasteHead) == 0 && len(m.pasteTail) == 0
	switch {
	case key == "!" && empty && !m.shellMode && m.viewKey == "":
		m.enterShellMode()
		return nil, true
	case m.shellRunning && key == "esc":
		m.interruptShell()
		return nil, true
	case m.shellMode && empty && (key == "backspace" || key == "esc"):
		m.leaveShellMode()
		return nil, true
	}
	return nil, false
}

// shellLine reports whether an entered line is a shell-mode command and
// returns the command: the whole line in shell mode, or the rest of a line
// that begins with "!" (pasted in one piece).
func (m *model) shellLine(text string) (string, bool) {
	if m.shellMode {
		return strings.TrimSpace(text), true
	}
	if m.viewKey == "" && strings.HasPrefix(text, "!") {
		return strings.TrimSpace(text[1:]), true
	}
	return "", false
}
