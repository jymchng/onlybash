//go:build linux

package webui

import (
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/test/chrome"
)

// A message that is sent before the conversation is read waits for it, and goes
// once. It was lost: the line was empty and nothing was sent.
func TestSentBeforeTheConversationIsRead(t *testing.T) {
	b := chrome.Start(t)
	for _, fails := range []bool{false, true} {
		hold := make(chan struct{})
		var broken atomic.Bool
		var sent atomic.Int32
		address := pageLab(t, func(_ http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "/send") {
				sent.Add(1)
			}
			if strings.HasSuffix(r.URL.Path, "/transcript") && strings.Contains(r.URL.Path, "ses_done") {
				<-hold
				if broken.Load() {
					panic(http.ErrAbortHandler)
				}
			}
			return false
		})
		come := sync.OnceFunc(func() { close(hold) })
		t.Cleanup(come) // before the server's, which waits for its answers
		broken.Store(fails)
		p := b.Phone()
		p.Go(address + "#code=standin-code")
		p.Press("Release notes for 2.4")
		p.Sees("Reading the conversation")
		p.Type("textarea", "Go on, early one")
		p.Press("Send")
		p.Sees("It goes as soon as the conversation is read.")
		p.Sees("Go on, early one")
		p.Shot("sent-early")
		if n := sent.Load(); n != 0 {
			t.Errorf("sent %d times before the conversation was there", n)
		}
		come()
		if fails {
			p.Sees("The conversation could not be read")
			p.Sees("Go on, early one")
			broken.Store(false)
			p.Press("Try again")
		}
		p.Until("the turn", `document.querySelector('#main .state:not([hidden])')`)
		p.Gone("It goes as soon as")
		if n := chrome.Eval[int](p, `document.querySelector('#main').innerText.split('Go on, early one').length - 1`); n != 1 || sent.Load() != 1 {
			t.Errorf("the message is there %d times and was sent %d times", n, sent.Load())
		}
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%q", w)
		}
	}
}
