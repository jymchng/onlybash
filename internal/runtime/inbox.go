package runtime

// The inbox carries what the user types while a turn runs. Claude Code
// hands such a message to the model at the next tool boundary, not after
// the turn: the run opens the session's inbox, reads it after each round
// of tool results, cannot finish while it holds messages, and gives back
// what is left when it stops some other way (failed, cancelled), so the
// client can send it as the next turn instead.

import "strings"

// UserMessage is one message typed while a turn ran.
type UserMessage struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type inbox struct {
	open bool
	msgs []UserMessage
}

// OpenInbox lets PostUserMessage reach the session's running turn.
func (r *Shells) OpenInbox(sessionID string) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inboxes == nil {
		r.inboxes = map[string]*inbox{}
	}
	if b := r.inboxes[sessionID]; b != nil {
		b.open = true
		return
	}
	r.inboxes[sessionID] = &inbox{open: true}
}

// PostUserMessage queues a message for the session's running turn. It
// reports false when no turn is running (or it is finishing): the client
// then sends the message as the next turn.
func (r *Shells) PostUserMessage(sessionID string, m UserMessage) bool {
	if r == nil || sessionID == "" || strings.TrimSpace(m.Text) == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.inboxes[sessionID]
	if b == nil || !b.open {
		return false
	}
	b.msgs = append(b.msgs, m)
	return true
}

// TakeUserMessages returns and clears the messages waiting for the turn.
func (r *Shells) TakeUserMessages(sessionID string) []UserMessage {
	if r == nil || sessionID == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.inboxes[sessionID]
	if b == nil || len(b.msgs) == 0 {
		return nil
	}
	out := b.msgs
	b.msgs = nil
	return out
}

// CloseInbox closes the inbox unless messages wait in it; those are
// returned (and the inbox stays open) so the run goes on with them. A
// check and a post cannot interleave, so no message is accepted after the
// run decided to finish.
func (r *Shells) CloseInbox(sessionID string) []UserMessage {
	if r == nil || sessionID == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.inboxes[sessionID]
	if b == nil {
		return nil
	}
	if len(b.msgs) > 0 {
		out := b.msgs
		b.msgs = nil
		return out
	}
	delete(r.inboxes, sessionID)
	return nil
}

// DropInbox closes the inbox whatever it holds and returns the messages
// the run never read (it failed or was cancelled).
func (r *Shells) DropInbox(sessionID string) []UserMessage {
	if r == nil || sessionID == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	b := r.inboxes[sessionID]
	delete(r.inboxes, sessionID)
	if b == nil {
		return nil
	}
	return b.msgs
}

// userMessageText is how a message typed mid-turn reaches the model.
func userMessageText(msgs []UserMessage) string {
	var b strings.Builder
	b.WriteString("The user sent a new message while you were working:\n")
	for i, m := range msgs {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(m.Text)
	}
	b.WriteString("\n\nTake it into account now: if it changes what you should do, adjust; otherwise answer it once the current step is done.")
	return b.String()
}
