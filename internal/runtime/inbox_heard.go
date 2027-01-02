package runtime

import "slices"

// maxHeard bounds the messages of ended turns that are remembered.
const maxHeard = 1000

// heardMessage is a message that a turn, now ended, has dealt with. turn is the
// one that read it, "" while it waits for one.
type heardMessage struct{ session, id, turn string }

// remember keeps which messages the ending turn of b has read, and which of
// those it left get a turn of their own: a sender on another computer whose
// answer was lost sends the same message again, perhaps after that turn. What
// a terminal typed and the turn left is not among them; it sends that as the
// next prompt; the output of a "!" command has its own way (KeepShellOutput).
// r.mu is held.
func (r *Shells) remember(sessionID string, b *inbox, left []UserMessage) {
	for _, id := range b.read {
		if !slices.ContainsFunc(left, func(m UserMessage) bool { return m.ID == id && !m.Keep && !m.needsTurn() }) {
			turn := b.taskID
			if slices.ContainsFunc(left, func(m UserMessage) bool { return m.ID == id && m.needsTurn() }) {
				turn = ""
			}
			r.heard = append(r.heard, heardMessage{sessionID, id, turn})
		}
	}
	if n := len(r.heard) - maxHeard; n > 0 {
		r.heard = slices.Delete(r.heard, 0, n)
	}
}

// heardAt is the index of a message among the remembered ones, -1 for none.
// r.mu is held.
func (r *Shells) heardAt(sessionID, id string) int {
	return slices.IndexFunc(r.heard, func(h heardMessage) bool { return h.session == sessionID && h.id == id })
}

// heardBy notes which turn has the message id now, "" for none. r.mu is held.
func (r *Shells) heardBy(sessionID, id, turn string) {
	if i := r.heardAt(sessionID, id); id != "" && i >= 0 {
		r.heard[i].turn = turn
	}
}

// ReadBy says which turn has read the message that was posted with id, "" while
// it waits for one. known is false for a message that nobody remembers.
func (r *Shells) ReadBy(sessionID, id string) (turn string, known bool) {
	if r == nil || id == "" {
		return "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.inboxes[sessionID] {
		if slices.Contains(b.read, id) {
			return b.taskID, true
		}
		if slices.ContainsFunc(b.msgs, func(m UserMessage) bool { return m.ID == id }) {
			return "", true
		}
	}
	if i := r.heardAt(sessionID, id); i >= 0 {
		return r.heard[i].turn, true
	}
	return "", false
}
