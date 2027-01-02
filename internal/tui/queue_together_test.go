package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
)

// say types a line and sends it, as a person does.
func (r *shellRun) say(line string, keys ...string) {
	r.t.Helper()
	r.m.input.SetValue("")
	if rest, ok := strings.CutPrefix(line, "!"); ok {
		r.m.enterShellMode()
		line = rest
	}
	r.m.input.SetValue(line)
	if len(keys) == 0 {
		keys = []string{"enter"}
	}
	for _, k := range keys {
		msg, _ := keyMsgFor(k)
		next, cmd := r.m.Update(msg)
		r.m = next.(model)
		if !r.m.shellRunning || r.m.running { // a command that runs is not waited for
			r.step(r.m, cmd)
		}
	}
}

func (r *shellRun) turns() (out []string) {
	for _, c := range r.sent(`"input":`) {
		if strings.Contains(c, "/tasks") {
			out = append(out, c)
		}
	}
	return out
}

// Card #538: what is typed while a ! command runs waits for its output, as in
// Claude Code, and then goes to that turn; it started one at once.
func TestMessagesWaitForAShellCommand(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.m.running, r.m.taskID = false, ""
	r.m.shellRunning = true
	r.say("what did it print")
	r.say("and is that right")
	r.say("!echo next")
	r.say("/init")
	if want := []string{"what did it print", "and is that right", "!echo next", "/init"}; !slices.Equal(r.m.queued, want) || r.m.running || len(r.turns()) != 0 {
		t.Fatalf("queued %q, running %v, sent %q", r.m.queued, r.m.running, r.turns())
	}
	if v := stripANSI(r.m.View()); !strings.Contains(v, "Running…") || !strings.Contains(v, "Queued · ctrl+x ctrl+s to send now") {
		t.Errorf("the screen:\n%s", v)
	}
	r.say("/status") // shows something only
	if r.m.info == nil || len(r.m.queued) != 4 {
		t.Errorf("/status waits: %q", r.m.queued)
	}
	r.m.info = nil
	next, cmd := r.m.Update(shellDoneMsg{command: "make", stdout: "it is built"})
	r.step(next, cmd)
	if sent := r.turns(); len(sent) != 1 || !strings.Contains(sent[0], "it is built") || strings.Contains(sent[0], "what did it print") {
		t.Fatalf("the output goes first: %q", sent)
	}
	next, cmd = r.m.Update(turnStartedMsg{taskID: "tsk_1"})
	r.step(next, cmd)
	if len(r.m.posted) != 0 || len(r.m.queued) != 4 {
		t.Fatalf("the turn takes no messages yet: posted %v, queued %q", r.m.posted, r.m.queued)
	}
	r.refuse = "/messages"
	r.event("task.started", nil)
	if len(r.m.posted) != 0 || !slices.Equal(r.m.queued, []string{"what did it print", "and is that right", "!echo next", "/init"}) || len(r.sent("is that right")) != 0 {
		t.Fatalf("refused, the order stays: posted %v, queued %q, sent %q", r.m.posted, r.m.queued, r.sent("is that right"))
	}
	r.refuse = ""
	r.event("task.started", nil)
	if len(r.m.posted) != 2 || !slices.Equal(r.m.queued, []string{"!echo next", "/init"}) {
		t.Errorf("posted %v, queued %q", r.m.posted, r.m.queued)
	}
}

// Messages that wait go as one turn; a command between them keeps its place.
func TestWaitingMessagesAreOneTurn(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.m.running, r.m.taskID = false, ""
	r.m.shellRunning = true
	r.m.queued = []string{"first", "second", "!echo next", "third"}
	next, cmd := r.m.Update(keyMsg("esc")) // stops the command: the model hears nothing of it
	r.step(next, cmd)
	sent := r.turns()
	if len(sent) != 1 || !strings.Contains(sent[0], `first\n\nsecond"`) || strings.Contains(sent[0], "third") {
		t.Fatalf("sent %q", sent)
	}
	if !slices.Equal(r.m.queued, []string{"!echo next", "third"}) {
		t.Errorf("queued %q", r.m.queued)
	}
	if said := stripANSI(strings.Join(r.m.history, "")); !strings.Contains(said, "❯ first\n\n❯ second\n") {
		t.Errorf("each is shown by itself:\n%s", said)
	}
}

// ctrl+x ctrl+s stops the command and all that it started, as in Claude Code.
// The model gets the output so far with the messages.
func TestSendNowStopsAShellCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a line for sh")
	}
	t.Setenv("SHELL", "/bin/sh")
	r := newShellRun(t)
	r.m.running, r.m.taskID = false, ""
	pid := filepath.Join(t.TempDir(), "pid")
	run := r.m.startShell("echo so far; sleep 60 & echo $! > " + pid + "; wait; echo never")
	ended := make(chan tea.Msg, 1)
	go func() { ended <- run() }()
	child := 0
	for end := time.Now().Add(20 * time.Second); child == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		raw, _ := os.ReadFile(pid)
		child, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
	}
	r.say("first")
	r.say("second")
	r.say("", "ctrl+x", "ctrl+s")
	var msg tea.Msg
	select {
	case msg = <-ended:
	case <-time.After(20 * time.Second):
		t.Fatal("the command goes on")
	}
	if p, err := os.FindProcess(child); err != nil || child == 0 || stillRuns(p) {
		t.Errorf("what it started, %d, goes on (%v)", child, err)
	}
	next, cmd := r.m.Update(msg)
	r.step(next, cmd)
	sent := r.turns()
	if len(sent) != 1 || !strings.Contains(sent[0], `first\n\nsecond"`) || !strings.Contains(sent[0], "so far") || !strings.Contains(sent[0], "The user stopped this command") || strings.Contains(sent[0], "exit-code") {
		t.Fatalf("sent %q", sent)
	}
	if said := stripANSI(strings.Join(r.m.history, "")); !strings.Contains(said, "never\n  ⎿  Interrupted\n\n❯ first\n") {
		t.Errorf("the screen:\n%s", said)
	}
	in := shellTurnInput(msg.(shellDoneMsg))
	if again := stripANSI(renderShellTurn(&r.m.opts, in, 80)); !strings.HasSuffix(again, "never\n  ⎿  Interrupted\n\n") {
		t.Errorf("opened again:\n%s", again)
	}
}

// stillRuns reports whether p lives: one that is dead and not yet collected by
// init does not.
func stillRuns(p *os.Process) bool {
	for range 100 {
		if p.Signal(syscall.Signal(0)) != nil {
			return false
		}
		if stat, err := os.ReadFile("/proc/" + strconv.Itoa(p.Pid) + "/stat"); err == nil && strings.Contains(string(stat), ") Z ") {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

// A ! line that waits stops the command too. One that ended by itself just
// before is shown and answered as ever.
func TestSendNowForAShellLine(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.m.running, r.m.taskID = false, ""
	stops := 0
	start := func() {
		r.m.shellRunning, r.m.shellCancel, r.m.queued = true, func() { stops++ }, []string{"!echo next"}
		r.say("", "ctrl+x", "ctrl+s")
	}
	start()
	if stops != 1 || !r.m.shellRunning || len(r.turns()) != 0 {
		t.Fatalf("stopped %d times, sent %q", stops, r.turns())
	}
	next, _ := r.m.Update(shellDoneMsg{command: "make", stopped: true})
	r.m = next.(model)
	if len(r.m.queued) != 0 || !r.m.shellRunning || !strings.HasSuffix(stripANSI(strings.Join(r.m.history, "")), "! echo next\n") {
		t.Errorf("the next line does not run: queued %q", r.m.queued)
	}
	start()
	next, cmd := r.m.Update(shellDoneMsg{command: "make", stdout: "it is built"})
	r.step(next, cmd)
	if sent := r.turns(); len(sent) != 1 || !strings.Contains(sent[0], "it is built") {
		t.Errorf("sent %q", sent)
	}
}

// What waits during /compact goes as one turn when it is done.
func TestMessagesWaitForCompact(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.m.running, r.m.taskID, r.m.compacting = false, "", true
	r.say("first")
	r.say("second")
	r.say("", "ctrl+x", "ctrl+s")
	if len(r.turns()) != 0 || len(r.m.queued) != 2 {
		t.Fatalf("sent %q, queued %q", r.turns(), r.m.queued)
	}
	next, cmd := r.m.Update(compactDoneMsg{res: &client.CompactResult{}})
	r.step(next, cmd)
	if sent := r.turns(); len(sent) != 1 || !strings.Contains(sent[0], `first\n\nsecond"`) {
		t.Errorf("sent %q", sent)
	}
}
