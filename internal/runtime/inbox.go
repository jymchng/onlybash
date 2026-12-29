package runtime

// The inbox carries what the user types while a turn runs. Claude Code
// hands such a message to the model at the next tool boundary, not after
// the turn: the run opens the session's inbox, reads it after each round
// of tool results, cannot finish while it holds messages, and gives back
// what is left when it stops some other way (failed, cancelled), so the
// client can send it as the next turn instead.

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// UserMessage is one message typed while a turn ran.
type UserMessage struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	// TaskID names the turn it was typed into; "" is the session's newest.
	// Two terminals can each have a turn in one session.
	TaskID string `json:"-"`
	// FileMentions and NamedFiles are what the person typed in Text, as in
	// Config.
	FileMentions []string `json:"-"`
	NamedFiles   []string `json:"-"`
	// NotTyped marks a message that the daemon or another agent wrote.
	NotTyped bool `json:"-"`
	// Shell marks a "!" command of the person with its output: an entry of its
	// own, as when it is a turn.
	Shell bool `json:"-"`
	// Keep has a message that the turn never read stay in the conversation:
	// its client is gone and cannot send it again.
	Keep bool `json:"-"`
	// From is who sent a NotTyped message, as the message_from of a turn.
	From string `json:"-"`
	// Stays marks a typed message whose terminal has left, or never waited:
	// nobody sends it again.
	Stays bool `json:"-"`
}

// needsTurn reports a message that the turn never read, that wants an answer
// and that no client sends again.
func (m *UserMessage) needsTurn() bool { return !m.Keep && !m.Shell && (m.Stays || m.NotTyped) }

// unread deals with what the turn left in its inbox when it ended without an
// answer. What a client still holds goes back to it, which sends it as the next
// turn; the rest is in no other place.
func (e *EngineImpl) unread(cfg *Config, st *runState, msgs []UserMessage) {
	for i := range msgs {
		switch m := &msgs[i]; {
		case m.needsTurn() && cfg.Unread != nil:
			cfg.Unread(m)
		case m.Keep || m.needsTurn():
			st.tr.Append(TranscriptEntry{Role: model.RoleUser, Content: m.Text, Timestamp: e.now(cfg)})
		}
	}
}

// leftBehind passes on what came for a run that ended before its loop began.
func (cfg *Config) leftBehind() {
	if cfg.Shells == nil || cfg.Unread == nil || cfg.Session == nil || cfg.Task == nil {
		return
	}
	for _, m := range cfg.Shells.DropInbox(cfg.Session.ID, cfg.Task.ID) {
		if m.needsTurn() {
			cfg.Unread(&m)
		}
	}
}

// inbox is one running turn's.
type inbox struct {
	taskID string
	msgs   []UserMessage
	read   []string // the ids of the messages that the turn has taken
}

// took notes which messages the turn has now. r.mu is held.
func (b *inbox) took(msgs []UserMessage) {
	for _, m := range msgs {
		if m.ID != "" {
			b.read = append(b.read, m.ID)
		}
	}
}

// inboxAt is the index of the task's inbox in the session, -1 for none.
// r.mu is held.
//
//go:noinline
func (r *Shells) inboxAt(sessionID, taskID string) int {
	return slices.IndexFunc(r.inboxes[sessionID], func(b *inbox) bool { return b.taskID == taskID })
}

func (r *Shells) removeInbox(sessionID string, i int) {
	if left := slices.Delete(r.inboxes[sessionID], i, i+1); len(left) > 0 {
		r.inboxes[sessionID] = left
	} else {
		delete(r.inboxes, sessionID)
	}
}

// OpenInbox lets PostUserMessage reach a running turn of the session.
func (r *Shells) OpenInbox(sessionID, taskID string) {
	if r == nil || sessionID == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inboxes == nil {
		r.inboxes = map[string][]*inbox{}
	}
	if r.inboxAt(sessionID, taskID) < 0 {
		r.inboxes[sessionID] = append(r.inboxes[sessionID], &inbox{taskID: taskID})
	}
}

// PostUserMessage queues a message for the running turn it names, or the
// session's newest. It reports false when that turn is not running (or it is
// finishing): the client then sends the message as the next turn.
func (r *Shells) PostUserMessage(sessionID string, m UserMessage) bool {
	if r == nil || sessionID == "" || strings.TrimSpace(m.Text) == "" {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if m.ID != "" && !m.Shell && slices.Contains(r.heard, heardMessage{sessionID, m.ID}) {
		return true
	}
	i := len(r.inboxes[sessionID]) - 1
	if m.TaskID != "" {
		i = r.inboxAt(sessionID, m.TaskID)
	}
	if i < 0 {
		return false
	}
	b := r.inboxes[sessionID][i]
	if m.ID != "" && (slices.Contains(b.read, m.ID) || slices.ContainsFunc(b.msgs, func(o UserMessage) bool { return o.ID == m.ID })) {
		return true // sent again, or KeepShellOutput was faster
	}
	b.msgs = append(b.msgs, m)
	r.wakeWaiting()
	return true
}

// KeepShellOutput is PostUserMessage for the output of a command whose client
// goes away (Keep). One that was posted before with the same id is not there
// twice: it only stays now, should the turn end before it reads it.
func (r *Shells) KeepShellOutput(sessionID string, m UserMessage) bool {
	m.Shell, m.Keep, m.NotTyped = true, true, true
	if r == nil {
		return false
	}
	r.mu.Lock()
	for _, b := range r.inboxes[sessionID] {
		if m.ID != "" && slices.Contains(b.read, m.ID) {
			r.mu.Unlock()
			return true
		}
		for i := range b.msgs {
			if m.ID != "" && b.msgs[i].ID == m.ID {
				b.msgs[i].Keep = true
				r.mu.Unlock()
				return true
			}
		}
	}
	r.mu.Unlock()
	return r.PostUserMessage(sessionID, m)
}

// WithdrawUserMessages takes back messages that no turn has read yet: they are
// out of the inbox, and their IDs are returned. A turn reads its inbox under
// the same lock, so a message is either read or withdrawn, never both.
func (r *Shells) WithdrawUserMessages(sessionID string, ids []string) []string {
	out := []string{}
	if r == nil {
		return out
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.inboxes[sessionID] {
		b.msgs = slices.DeleteFunc(b.msgs, func(m UserMessage) bool {
			mine := !m.NotTyped && slices.Contains(ids, m.ID)
			if mine {
				out = append(out, m.ID)
			}
			return mine
		})
	}
	return out
}

// LeaveUserMessages says that the terminal which sent the messages leaves: those
// that no turn has read are not sent again.
func (r *Shells) LeaveUserMessages(sessionID string, ids []string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.inboxes[sessionID] {
		for i := range b.msgs {
			if m := &b.msgs[i]; !m.NotTyped && slices.Contains(ids, m.ID) {
				m.Stays = true
			}
		}
	}
}

// TakeUserMessages returns and clears the messages waiting for the turn.
func (r *Shells) TakeUserMessages(sessionID, taskID string) []UserMessage {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.inboxAt(sessionID, taskID)
	if i < 0 {
		return nil
	}
	b := r.inboxes[sessionID][i]
	out := b.msgs
	b.msgs = nil
	b.took(out)
	return out
}

// CloseInbox closes the turn's inbox unless messages wait in it; those are
// returned (and the inbox stays open) so the run goes on with them. A
// check and a post cannot interleave, so no message is accepted after the
// run decided to finish.
func (r *Shells) CloseInbox(sessionID, taskID string) []UserMessage {
	return r.closeInbox(sessionID, taskID, false)
}

// DropInbox closes the inbox whatever it holds and returns the messages
// the run never read (it failed or was cancelled).
func (r *Shells) DropInbox(sessionID, taskID string) []UserMessage {
	return r.closeInbox(sessionID, taskID, true)
}

func (r *Shells) closeInbox(sessionID, taskID string, always bool) []UserMessage {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	i := r.inboxAt(sessionID, taskID)
	if i < 0 {
		return nil
	}
	b := r.inboxes[sessionID][i]
	out := b.msgs
	b.msgs = nil
	b.took(out)
	if always || len(out) == 0 {
		r.remember(sessionID, b, out)
		r.removeInbox(sessionID, i)
	}
	return out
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

// addShellOutput adds a "!" command that ended while the turn ran; more is
// what a UserPromptSubmit hook has to say to it.
func (e *EngineImpl) addShellOutput(cfg *Config, st *runState, text, more string) {
	entry := TranscriptEntry{Role: model.RoleUser, Content: text + more, Timestamp: e.now(cfg)}
	if more != "" {
		entry.Shown = &core.Shown{Text: text}
	}
	st.tr.Append(entry)
}
