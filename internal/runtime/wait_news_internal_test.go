package runtime

import (
	"context"
	"testing"
	"time"
)

// A turn that waits for its background agents goes on for what concerns it,
// and not for the agents of another conversation: it ended then, and its own
// agents' answers were lost.
func TestWaitForOwnAgents(t *testing.T) {
	for name, news := range map[string]func(*Shells){
		"its agent ended": func(r *Shells) { r.AgentEnded("ses", "done") },
		"an agent wrote":  func(r *Shells) { r.QueueMessage("ses", &SessionMessage{Text: "look here"}) },
		"a person wrote":  func(r *Shells) { r.PostUserMessage("ses", UserMessage{TaskID: "tsk", Text: "hurry"}) },
		"a notice came":   func(r *Shells) { r.Notify("ses", "news") },
	} {
		r := NewShells()
		r.OpenInbox("ses", "tsk")
		r.OpenInbox("ses", "tsk_2")
		r.AgentStarted("ses")
		r.AgentStarted("other")
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		got := make(chan bool, 1)
		go func() { got <- r.waitNews(ctx, "ses", "tsk") }()
		quiet := func(what string) {
			select {
			case <-got:
				t.Fatalf("%s: it did not wait: %s", name, what)
			case <-time.After(30 * time.Millisecond):
			}
		}
		quiet("nothing happened")
		r.AgentEnded("other", "done")
		quiet("another conversation's agent ended")
		r.PostUserMessage("ses", UserMessage{TaskID: "tsk_2", Text: "hello"})
		quiet("a message for another turn")
		news(r)
		if !<-got {
			t.Errorf("%s: it did not hear of it", name)
		}
		cancel()
	}
}
