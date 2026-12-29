package runtime

import "slices"

// maxHeard bounds the messages of ended turns that are remembered.
const maxHeard = 1000

// heardMessage is a message that a turn, now ended, has dealt with.
type heardMessage struct{ session, id string }

// remember keeps which messages the ending turn of b has read, and which of
// those it left get a turn of their own: a sender on another computer whose
// answer was lost sends the same message again, perhaps after that turn. What
// a terminal typed and the turn left is not among them; it sends that as the
// next prompt; the output of a "!" command has its own way (KeepShellOutput).
// r.mu is held.
func (r *Shells) remember(sessionID string, b *inbox, left []UserMessage) {
	for _, id := range b.read {
		if !slices.ContainsFunc(left, func(m UserMessage) bool { return m.ID == id && !m.Keep && !m.needsTurn() }) {
			r.heard = append(r.heard, heardMessage{sessionID, id})
		}
	}
	if n := len(r.heard) - maxHeard; n > 0 {
		r.heard = slices.Delete(r.heard, 0, n)
	}
}
