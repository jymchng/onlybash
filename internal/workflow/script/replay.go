package script

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
)

// Answer is what an agent gave a script. A run that is started again with the
// answers of the one before need not ask those agents again.
type Answer struct {
	ID    int             `json:"id"`
	Key   string          `json:"key"` // of the call
	Value json.RawMessage `json:"value"`
}

// callKey tells calls apart: the prompt and the options as the script gave
// them, but not the phase, which is only shown.
func callKey(m Report) string {
	h := sha256.New()
	h.Write([]byte(m.Prompt))
	h.Write([]byte{0})
	h.Write(m.Options)
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// replay gives a script the saved answers in the order in which it first got
// them: a script has no other input, so it makes the same calls again, under
// the same numbers. From the first call that differs on nothing is saved.
type replay struct {
	send func(Answer)

	mu      sync.Mutex
	left    []Answer // in their order
	called  int      // calls the script made
	idle    bool     // it waits: an answer whose call has not come holds up nobody
	closed  bool
	changed *sync.Cond
}

func newReplay(saved []Answer, send func(Answer)) *replay {
	p := &replay{send: send, left: append([]Answer(nil), saved...)}
	p.changed = sync.NewCond(&p.mu)
	return p
}

// call notes a call of the script and reports whether its answer is saved.
func (p *replay) call(id int, key string) (Answer, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.called, p.idle = id, false
	defer p.changed.Signal()
	for _, a := range p.left {
		if a.ID == id && a.Key == key {
			return a, true
		}
		if a.ID == id {
			p.drop(id)
			break
		}
	}
	return Answer{}, false
}

// drop forgets the answers of the calls from id on. p.mu is held.
func (p *replay) drop(id int) {
	kept := p.left[:0]
	for _, a := range p.left {
		if a.ID < id {
			kept = append(kept, a)
		}
	}
	p.left = kept
}

// waits notes whether the script computes nothing until an answer comes.
func (p *replay) waits(idle bool) {
	p.mu.Lock()
	p.idle = idle
	p.mu.Unlock()
	p.changed.Signal()
}

func (p *replay) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.changed.Signal()
}

// run sends the answers until close, on a goroutine of its own: an engine that
// writes does not read.
func (p *replay) run() {
	for {
		p.mu.Lock()
		at := p.next()
		for at < 0 && !p.closed {
			p.changed.Wait()
			at = p.next()
		}
		if p.closed {
			p.mu.Unlock()
			return
		}
		a := p.left[at]
		p.left = append(p.left[:at], p.left[at+1:]...)
		p.mu.Unlock()
		p.send(a)
	}
}

// next is the answer to send now, or -1. p.mu is held.
func (p *replay) next() int {
	for i, a := range p.left {
		if a.ID <= p.called {
			return i
		}
		if !p.idle { // its call may be on its way
			return -1
		}
	}
	return -1
}
