package tui

import (
	"slices"
	"strings"
	"testing"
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

// ctrl+x ctrl+s does not wait for the command, which goes on: it may be a
// server that runs for hours.
func TestSendNowBesideAShellCommand(t *testing.T) {
	t.Parallel()
	r := newShellRun(t)
	r.m.running, r.m.taskID = false, ""
	r.m.shellRunning = true
	r.m.queued = []string{"first", "second"}
	r.say("", "ctrl+x", "ctrl+s")
	if sent := r.turns(); len(sent) != 1 || !strings.Contains(sent[0], `first\n\nsecond"`) || !r.m.shellRunning || !r.m.running {
		t.Fatalf("sent %q, command runs %v, turn %v", sent, r.m.shellRunning, r.m.running)
	}
	// Nothing but a command waits: it cannot go beside the other one.
	r.m.running = false
	r.m.queued = []string{"!echo next"}
	r.say("", "ctrl+x", "ctrl+s")
	if len(r.turns()) != 1 || len(r.m.queued) != 1 {
		t.Errorf("sent %q, queued %q", r.turns(), r.m.queued)
	}
}
