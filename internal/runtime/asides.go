package runtime

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
)

// aside is what an async hook said, until a request takes it.
type aside struct {
	event, said string
	once        bool // not for a conversation that has it
}

func (a aside) text() string {
	return "Output of a background " + a.event + " hook the user configured:\n" + a.said
}

// Aside is Notify for what an async hook said, which is worth no turn, not
// even one more step of this one: it goes with the session's next request.
// The person sees no row of it. What is said once is left out when the
// conversation has it by then.
func (r *Shells) Aside(sessionID, event, said string, once bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.asides == nil {
		r.asides = map[string][]aside{}
	}
	n := 0
	for _, a := range r.asides[sessionID] {
		n += len(a.said)
	}
	if n < maxAsides {
		r.asides[sessionID] = append(r.asides[sessionID], aside{event, said, once})
	}
}

// nextNotices are takeNotices and the asides, for a request that goes on with
// entries. A turn that is about to end does not take asides: they keep none
// going.
func (r *Shells) nextNotices(sessionID, turn string, mode core.PermissionMode, entries func() []TranscriptEntry) notices {
	out := r.takeNotices(sessionID, turn, mode, true)
	out.texts = append(out.texts, r.takeAsides(sessionID, entries)...)
	return out
}

// takeAsides are the texts for a request that goes on with entries. Only here
// is it certain what the conversation has: one hook can end while another's
// text waits, or was taken and is not in the transcript yet. Entries are a
// copy, so they are asked for only when there is such a text.
func (r *Shells) takeAsides(sessionID string, entries func() []TranscriptEntry) (texts []string) {
	r.mu.Lock()
	waiting := r.asides[sessionID]
	delete(r.asides, sessionID)
	r.mu.Unlock()
	var have []TranscriptEntry
	for i, a := range waiting {
		if a.once {
			if have == nil {
				have = entries()
			}
			if slices.Contains(waiting[:i], a) || saidIn(have, a.said) {
				continue
			}
		}
		texts = append(texts, a.text())
	}
	return texts
}

// saidIn reports whether an entry has the text, as a hook said it or as
// noticeMessage writes it.
func saidIn(entries []TranscriptEntry, said string) bool {
	written := breakTags(said)
	return slices.ContainsFunc(entries, func(t TranscriptEntry) bool {
		return strings.Contains(t.Content, said) || strings.Contains(t.Content, written)
	})
}
