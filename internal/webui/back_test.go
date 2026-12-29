//go:build linux

package webui

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/test/chrome"
)

// Going back to an earlier message: what it does stands there before a button
// that does it, and the message is in the line after it.
func TestGoingBackOnThePage(t *testing.T) {
	b := chrome.Start(t)
	var lost atomic.Bool
	var done atomic.Int32
	address := pageLab(t, func(_ http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/rewind") {
			if lost.Load() {
				panic(http.ErrAbortHandler)
			}
			if r.Method == http.MethodPost && strings.Contains(bodyOf(r), "confirmed") {
				done.Add(1)
			}
		}
		return false
	})
	for name, p := range map[string]*chrome.Page{"phone": b.Phone(), "desk": b.Desk()} {
		done.Store(0)
		p.Go(address + "#code=standin-code")
		p.Press("Release notes for 2.4")
		p.Until("the link", `document.querySelector('#main a.more')`)
		chrome.Eval[any](p, `(document.querySelector('#main a.more').click(), null)`)
		lost.Store(true)
		p.Press("Go back to an earlier message")
		p.Sees("That did not work")
		p.Shot("back-lost-" + name)
		lost.Store(false)
		p.Press("Try again")
		p.Sees("And a third")
		p.Shot("back-messages-" + name)

		p.Press("Now <img")
		p.Sees("What goes back")
		p.Sees("That cannot be undone.")
		p.Sees("1 file is put back")
		p.Sees("1 file is deleted, as it was not there")
		p.Sees("1 file stays as it is")
		p.Until("the focus on the question", `document.activeElement.textContent.startsWith('Go back to before')`)
		p.Shot("back-ask-" + name)
		if bad := chrome.Eval[string](p, `[...document.querySelectorAll('#main button, #main .pick')].filter((n) => n.checkVisibility() && (n.getBoundingClientRect().height < 43.5 || n.getBoundingClientRect().right > innerWidth)).map((n) => n.outerHTML).join('\n') + (document.documentElement.scrollWidth > innerWidth ? 'too wide' : '') + (document.querySelector('#main img, #main script') ? 'markup' : '')`); bad != "" {
			t.Errorf("%s: %s", name, bad)
		}
		p.Press("Only the conversation")
		p.Gone("put back")
		p.Until("the focus on the choice", `document.activeElement.value === 'conversation'`)
		p.Press("Leave it as it is")
		p.Sees("And a third")
		if done.Load() != 0 {
			t.Errorf("%s: something was done before the yes", name)
		}

		// One without a snapshot, and the first one.
		p.Press("And a third")
		p.Sees("Files cannot be put back: the snapshot is gone")
		p.Press("Leave it as it is")
		p.Press("Write the release notes")
		p.Sees("It is the first message")
		p.Until("only the files can be chosen", `document.querySelector('input[value=conversation]').disabled && document.querySelector('input[value=files]').checked`)
		p.Press("Leave it as it is")

		// Only the files, and taking that back.
		yes := func(text string) {
			p.Until("the button "+text, `[...document.querySelectorAll('#main .asks .main-one')].some((n) => n.textContent === '`+text+`')`)
			chrome.Eval[any](p, `(document.querySelector('#main .asks .main-one').click(), null)`)
		}
		p.Press("Now <img")
		p.Press("Only the files")
		p.Gone("That cannot be undone.")
		yes("Go back")
		p.Sees("2 files are as before.")
		p.Until("the focus on what was done", `document.activeElement.textContent === '2 files are as before.'`)
		undo := chrome.Eval[string](p, `document.querySelector('#main .asks button').textContent`)
		p.Shot("back-files-" + name)
		p.Press(undo)
		yes(undo)
		p.Until("what was done", `document.querySelector('#main .goback p')?.textContent === '2 files are as before.' && !document.querySelector('#main .goback button')`)
		if done.Load() != 2 {
			t.Errorf("%s: done %d times", name, done.Load())
		}
		done.Store(0)
		p.Press("Back to the conversation")
		p.Until("the link", `document.querySelector('#main a.more')`)
		chrome.Eval[any](p, `(document.querySelector('#main a.more').click(), null)`)
		p.Press("Go back to an earlier message")

		p.Press("Now <img")
		p.Sees("What goes back")
		p.Until("the button", `[...document.querySelectorAll('#main button')].some((n) => n.textContent === 'Go back')`)
		chrome.Eval[any](p, `([...document.querySelectorAll('#main button')].find((n) => n.textContent === 'Go back').click(), null)`)
		p.Until("the message is in the line", `document.querySelector('textarea')?.value.startsWith('Now <img')`)
		p.Shot("back-done-" + name)
		if done.Load() != 1 {
			t.Errorf("%s: done %d times", name, done.Load())
		}
		chrome.Eval[any](p, `(sessionStorage.clear(), document.querySelector('textarea').value = '', location.hash = '#/c/ses_failed/back', null)`)
		p.Sees("There is no message to go back to yet.")
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%s: %q", name, w)
		}
	}
}
