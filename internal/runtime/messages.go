package runtime

import (
	"slices"

	"github.com/jymchng/onlybash/internal/core"
)

// SessionMessage is another agent's message to a session whose turn runs. The
// turn reads it with its notices; one that it did not read any more gets a
// turn of its own (the server's turn gates).
type SessionMessage struct {
	Text string
	Row  core.Notice
	// ID is what its sender calls it, "" for one that is not sent again.
	ID string
	// From is who sent it, as the message_from of a turn it starts.
	From string
	// Reply is where the answer of the turn that reads it goes, nil for
	// nowhere: metadata for that turn.
	Reply map[string]string
	// Sender is the permission mode of the agent that sent it, "" for no limit. A
	// turn in a looser one does not read it: it gets a turn of its own.
	Sender core.PermissionMode
	// Typed marks the words of a person whose terminal has left. A turn that
	// they start is that person's; FileMentions and NamedFiles as in Config.
	Typed                    bool
	FileMentions, NamedFiles []string

	// Guarded by Shells.mu.
	read bool
	turn string // the turn that read it, or is about to
	left string // the turn that left it for the next
}

// QueueMessage leaves m for the session's running turn.
func (r *Shells) QueueMessage(sessionID string, m *SessionMessage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.messages == nil {
		r.messages = map[string][]*SessionMessage{}
	}
	r.messages[sessionID] = append(r.messages[sessionID], m)
	r.wakeWaiting()
}

// NextMessage is the session's oldest message that no turn has read, or nil.
func (r *Shells) NextMessage(sessionID string) *SessionMessage {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if ms := r.messages[sessionID]; len(ms) > 0 {
		return ms[0]
	}
	return nil
}

// ClaimMessage takes m, the session's oldest message, as the input of the new
// turn, which reads the others when it begins. It reports false when a turn has
// read m meanwhile.
func (r *Shells) ClaimMessage(sessionID string, m *SessionMessage, turn string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	ms := r.messages[sessionID]
	if len(ms) == 0 || ms[0] != m {
		return false
	}
	for _, o := range ms {
		o.turn = turn
	}
	m.read = true
	r.heardBy(sessionID, m.ID, turn)
	r.setMessages(sessionID, ms[1:])
	return true
}

// UnclaimMessage puts m back: the turn it was to start could not be created.
func (r *Shells) UnclaimMessage(sessionID string, m *SessionMessage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	m.read, m.turn = false, ""
	r.heardBy(sessionID, m.ID, "")
	r.setMessages(sessionID, append([]*SessionMessage{m}, r.messages[sessionID]...))
}

// DropMessages forgets the unread messages of a session that is gone.
func (r *Shells) DropMessages(sessionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.messages, sessionID)
}

// MessageTurn says whether a turn has read m, and which.
func (r *Shells) MessageTurn(m *SessionMessage) (turn string, read bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return m.turn, m.read
}

// TakeReplies returns, once each, the Reply of the messages that turn has read.
// With unread, those nobody has read count as well: their senders are not to
// wait for a turn that may never come.
func (r *Shells) TakeReplies(sessionID, turn string, unread bool) []map[string]string {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.replies[turn]
	delete(r.replies, turn)
	if unread {
		for _, m := range r.messages[sessionID] {
			if m.Reply != nil {
				out, m.Reply = append(out, m.Reply), nil
			}
		}
	}
	return out
}

// readMessages adds the session's messages to out, for a turn in mode. r.mu is
// held.
func (r *Shells) readMessages(sessionID, turn string, mode core.PermissionMode, out *notices) {
	var left []*SessionMessage
	for _, m := range r.messages[sessionID] {
		if m.Sender != "" && core.NarrowPermissionMode(mode, m.Sender) != mode {
			m.turn, m.left = "", turn
			left = append(left, m)
			continue
		}
		m.read, m.turn, out.wrote = true, turn, true
		r.heardBy(sessionID, m.ID, turn)
		out.add(m.Text, m.Row)
		if m.Reply != nil {
			if r.replies == nil {
				r.replies = map[string][]map[string]string{}
			}
			r.replies[turn] = append(r.replies[turn], m.Reply)
		}
	}
	r.setMessages(sessionID, left)
}

// hasMessages reports whether there is one that the turn taskID did not leave.
// r.mu is held.
func (r *Shells) hasMessages(sessionID, taskID string) bool {
	return slices.ContainsFunc(r.messages[sessionID], func(m *SessionMessage) bool { return m.left == "" || m.left != taskID })
}

func (r *Shells) setMessages(sessionID string, ms []*SessionMessage) {
	if len(ms) == 0 {
		delete(r.messages, sessionID)
		return
	}
	r.messages[sessionID] = slices.Clip(ms)
}
