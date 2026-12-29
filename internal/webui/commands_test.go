//go:build linux

package webui

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/test/chrome"
)

// The commands after a / in the page, at both sizes.
func TestCommandsOnThePage(t *testing.T) {
	b := chrome.Start(t)
	var sent atomic.Int32
	rows := `[...document.querySelectorAll('.offered li')].map((n) => n.firstChild.textContent.split(' ')[0]).join()`
	line := func(p *chrome.Page, text string) {
		t.Helper()
		p.Until("the line", `document.querySelector('#line')`)
		chrome.Eval[any](p, `(() => { const f = document.querySelector('#line'); f.value = ''; f.dispatchEvent(new Event('input')); return null; })()`)
		p.Type("#line", text)
	}
	send := `(document.querySelector('#line').form.requestSubmit(), null)`
	for name, p := range map[string]*chrome.Page{"phone": b.Phone(), "desk": b.Desk()} {
		address := pageLab(t, func(_ http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "/send") {
				sent.Add(1)
			}
			return false
		})
		p.Go(address + "#code=standin-code")
		p.Press("Release notes for 2.4")
		line(p, "/")
		p.Until("all of them, the terminal's last", rows+` === '/compact,/clear,/context,/btw,/recap,/release,/permissions'`)
		p.Shot("commands-" + name)
		line(p, "/ne")
		p.Until("by another name", rows+` === '/clear'`)

		line(p, "/btw is the archive old?")
		chrome.Eval[any](p, send)
		p.Until("the answer beside", `document.querySelector('.sidenote strong')?.textContent === 'Yes'`)
		p.Sees("is the archive old?")
		if name == "desk" { // Enter runs what is marked
			line(p, "/rec")
			chrome.Eval[any](p, `((real) => { window.matchMedia = (q) => (q === '(any-pointer: fine)' ? { matches: true } : real.call(window, q)); return null; })(window.matchMedia)`) // a mouse, which this Chrome has not
			p.Until("one", rows+` === '/recap'`)
			p.Key("Enter")
		} else {
			line(p, "/recap")
			chrome.Eval[any](p, send)
		}
		p.Sees("the tag is missing.")
		p.Until("the line is empty", `document.querySelector('#line').value === ''`)
		p.Shot("beside-" + name)
		chrome.Eval[any](p, `([...document.querySelectorAll('.sidenote button')].at(-1).click(), null)`)
		p.Until("one is closed", `document.querySelectorAll('.sidenote').length === 1`)

		for text, want := range map[string]string{
			"/permissions":   "/permissions is for the terminal. There, go on with: onlybash --resume ",
			"/allowed-tools": "/permissions is for the terminal.",
			"/nothing here":  "Unknown command: /nothing",
			"/btw":           "Write the question behind it",
		} {
			line(p, text)
			chrome.Eval[any](p, send)
			p.Until(text, `document.querySelector('.offers:not([hidden]) p')?.textContent.startsWith('`+want+`') && document.querySelector('#line').value === '`+text+`'`)
		}
		p.Shot("terminal-" + name)
		line(p, "!")
		p.Until("a shell command", `document.querySelector('.offers:not([hidden]) p')?.textContent.startsWith('A command after !')`)
		if n := sent.Load(); n != 0 {
			t.Errorf("%s: %d of them were sent as messages", name, n)
		}

		line(p, "/compact keep the names")
		chrome.Eval[any](p, send)
		p.Sees("about 48,200 tokens are now 2,100")
		p.Until("what was beside is still there", `document.querySelectorAll('.sidenote').length === 1`)
		line(p, "/context")
		chrome.Eval[any](p, send)
		p.Sees("48,200 of 155,000 tokens (31%)")
		p.Until("it opens there", `document.activeElement.className === 'room' && document.activeElement.getBoundingClientRect().top < innerHeight - 200`)
		p.Shot("context-" + name)
		chrome.Eval[any](p, `(location.hash = '#/c/ses_done', null)`)
		line(p, "/release 2.4")
		chrome.Eval[any](p, send)
		p.Until("a message", `[...document.querySelectorAll('.you')].at(-1).innerText.includes('/release 2.4')`)
		p.Until("it went", `!document.body.textContent.includes('Sending…')`)
		if n := sent.Swap(0); n != 1 {
			t.Errorf("%s: a command of one's own was sent %d times", name, n)
		}
		line(p, "/etc/hosts is a path")
		chrome.Eval[any](p, `(document.querySelector('#line').value = '', location.hash = '#/new', null)`)
		p.Type("#first", "/permissions")
		p.Press("Start")
		p.Sees("/permissions is for the terminal, or for a conversation that has begun.")
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%s: %q", name, w)
		}
	}
}
