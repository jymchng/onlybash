package runtime

import "testing"

// A message whose answer was lost is sent again: also when the turn that read
// it has ended, the sender may not take it for one that never arrived.
func TestMessageSentAgainAfterTheTurn(t *testing.T) {
	r := NewShells()
	r.OpenInbox("ses_1", "tsk_1")
	agent := UserMessage{ID: "msg_a", Text: "look at the logs", TaskID: "tsk_1", NotTyped: true, From: "m:ses_9"}
	typed := UserMessage{ID: "msg_t", Text: "and the tests", TaskID: "tsk_1"}
	if !r.PostUserMessage("ses_1", agent) || !r.PostUserMessage("ses_1", agent) {
		t.Fatal("refused")
	}
	if got := r.TakeUserMessages("ses_1", "tsk_1"); len(got) != 1 {
		t.Fatalf("read %d times", len(got))
	}
	r.PostUserMessage("ses_1", typed)
	if left := r.DropInbox("ses_1", "tsk_1"); len(left) != 1 {
		t.Fatalf("left %+v", left)
	}
	if !r.PostUserMessage("ses_1", agent) {
		t.Error("a message that the turn has read is refused, and would start another turn")
	}
	if r.PostUserMessage("ses_1", typed) {
		t.Error("a message that no turn has read counts as read")
	}
	if r.PostUserMessage("ses_2", agent) {
		t.Error("counts for another conversation")
	}
	// The next turn does not get it a second time.
	r.OpenInbox("ses_1", "tsk_2")
	agent.TaskID = ""
	r.PostUserMessage("ses_1", agent)
	if got := r.TakeUserMessages("ses_1", "tsk_2"); len(got) != 0 {
		t.Errorf("again: %+v", got)
	}
	for range 2 * maxHeard {
		r.remember("ses_3", &inbox{read: []string{"x"}}, nil)
	}
	if len(r.heard) != maxHeard {
		t.Errorf("%d kept", len(r.heard))
	}
}
