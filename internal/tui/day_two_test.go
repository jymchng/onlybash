package tui

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Card #411: what a day of use had left.

// A stopped turn reads as stopped after reopening, and its command keeps what
// it had printed.
func TestStoppedTurnReopened(t *testing.T) {
	call := func(id string) map[string]any {
		return map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": id, "name": "bash", "arguments": `{"command":"make"}`}}}
	}
	out := PlainTranscript([]map[string]any{
		{"role": "user", "content": "one"},
		{"role": "assistant", "content": "half", "stopped": true},
		{"role": "user", "content": "two"},
		call("c1"),
		{"role": "tool", "name": "bash", "tool_call_id": "c1", "stopped": true, "content": `{"error":"command interrupted","exit_code":-1,"ok":false,"stderr":"","stdout":"cc a.c\ncc b.c\n"}`},
		{"role": "user", "content": "three"},
		call("c2"),
		{"role": "tool", "name": "bash", "tool_call_id": "c2", "content": `{"error":"command interrupted","exit_code":-1,"ok":false,"stderr":"","stdout":""}`},
	}, 80)
	const mark = "■ Interrupted · What should OnlyBash do instead?\n\n"
	at := 0
	for _, want := range []string{"half", mark, "❯ two", "  ⎿  cc a.c\n     cc b.c\n", mark, "❯ three", "Error: command interrupted"} {
		i := strings.Index(out[at:], want)
		if i < 0 {
			t.Fatalf("no %q after byte %d of\n%s", want, at, out)
		}
		at += i + len(want)
	}
	if strings.Count(out, mark) != 2 {
		t.Errorf("%s", out)
	}
	// The agents hub, and another terminal on the conversation, say the same.
	m := newModel(plainOpts())
	m.running = true
	next, _ := m.handleEvent(&core.Event{Type: "task.cancelled", Data: map[string]any{}})
	if body := stripANSI(next.conversationBody()); !strings.Contains(body, "■ Interrupted") {
		t.Errorf("%s", body)
	}
}

// The first Tab opens the comment field, however soon it comes, and the
// comment typed at once is kept; the Enter of a person who was typing
// something else still answers nothing.
func TestCommentAtOnce(t *testing.T) {
	press := func(m model, keys ...tea.KeyMsg) model { // pressKeys ends the pause
		for _, k := range keys {
			m = update(t, m, k)
		}
		return m
	}
	m, sent := commentPrompt(t, newModel(plainOpts()), false)
	m.question.pauseEnds = time.Now().Add(questionPause)
	m = press(m, kTab, commentRunes("use"), commentRunes(" -n"), kEnter)
	if m.question == nil || !m.question.comment || m.question.comments[0] != "use -n" || len(*sent) != 0 {
		t.Fatalf("%+v, sent %v", m.question, *sent)
	}
	m.question.pauseEnds = time.Time{}
	m = answerWith(t, m, kEnter)
	if len(*sent) != 1 {
		t.Fatalf("sent %v", *sent)
	}
	// Text without the Tab is still not for the prompt.
	m, sent = commentPrompt(t, newModel(plainOpts()), false)
	m.question.pauseEnds = time.Now().Add(questionPause)
	if m = press(m, commentRunes("1"), kEnter); m.question == nil || len(*sent) != 0 {
		t.Fatalf("answered by typing: %v", *sent)
	}
}

// ctrl+b moves a command that runs, not one that waits for the person's yes.
func TestNoBackgroundHintBeforeTheYes(t *testing.T) {
	m, _ := commentPrompt(t, newModel(plainOpts()), false)
	next, _ := m.handleEvent(&core.Event{Type: "tool.start", Data: map[string]any{"tool": "bash", "tool_call_id": "c1", "command": "make", "arguments": `{"command":"make"}`}})
	m = *next
	if strings.Contains(stripANSI(m.conversationBody()), "ctrl+b") {
		t.Error("the hint shows while the command waits")
	}
	m.question = nil
	if !strings.Contains(stripANSI(m.conversationBody()), "ctrl+b") {
		t.Error("no hint while it runs")
	}
}

// A run that was stopped does not wait for the hooks of a daemon that is
// stuck.
func TestStoppedRunLeavesASilentDaemon(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var errb bytes.Buffer
	start := time.Now()
	endPrinted(ctx, &Options{Client: client.New(srv.URL), Err: &errb, PrintResult: true, NoPersistence: true}, "ses_1", "tsk_1")
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("it took %s", took)
	}
	for _, want := range []string{"not all work was stopped", "the daemon does not answer", "may not be deleted"} {
		if !strings.Contains(errb.String(), want) {
			t.Errorf("no %q in %s", want, errb.String())
		}
	}
}

// A row with joined emoji cannot run into the next one, whatever width the
// terminal gives them.
func TestJoinedEmojiKeepTheirRow(t *testing.T) {
	m := newModel(Options{})
	m.width, m.height = 60, 20
	m.history = append(m.history, "one\n👩\u200d👩\u200d👧\u200d👦 family\n")
	for _, l := range strings.Split(m.View(), "\n") {
		if joined := strings.Contains(l, "family"); joined != strings.HasPrefix(l, "\x1b[?7l") || joined != strings.HasSuffix(l, "\x1b[?7h") {
			t.Errorf("%q", l)
		}
	}
}
