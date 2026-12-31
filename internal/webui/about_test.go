//go:build linux

package webui

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/test/chrome"
)

// bodyOf reads what the page sent and leaves it there.
func bodyOf(r *http.Request) string {
	all, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(all))
	return string(all)
}

// Name, model, effort and cost of a conversation on the page.
func TestAboutOnThePage(t *testing.T) {
	b := chrome.Start(t)
	var lost atomic.Bool
	var sent atomic.Value
	address := pageLab(t, func(_ http.ResponseWriter, r *http.Request) bool {
		if lost.Load() && strings.HasPrefix(r.URL.Path, "/web/sessions/") {
			panic(http.ErrAbortHandler)
		}
		if strings.HasSuffix(r.URL.Path, "/send") {
			sent.Store(bodyOf(r))
		}
		return false
	})
	const turn = `document.querySelector('#main .state:not([hidden])')`
	for name, p := range map[string]*chrome.Page{"phone": b.Phone(), "desk": b.Desk()} {
		p.Go(address + "#code=standin-code")
		p.Sees("Release notes for 2.4")
		lost.Store(true)
		p.Press("Release notes for 2.4")
		p.Until("the link", `document.querySelector('#main a.more')`)
		chrome.Eval[any](p, `(document.querySelector('#main a.more').click(), null)`)
		p.Sees("This could not be read")
		p.Shot("about-lost-" + name)
		lost.Store(false)
		p.Press("Try again")
		p.Sees("Cost so far")
		p.Sees("$1.83")
		p.Sees("1,204,311")
		p.Shot("about-" + name)
		chrome.Eval[any](p, `(document.querySelector('#name').value = 'a long name '.repeat(9), null)`)
		if bad := chrome.Eval[string](p, `[...document.querySelectorAll('#main button, #main select, #main input, #main a')].filter((n) => n.checkVisibility() && (n.getBoundingClientRect().height < 43.5 || n.getBoundingClientRect().right > innerWidth || !(n.innerText || n.getAttribute('aria-label') || n.labels?.length))).map((n) => n.outerHTML).join('\n') + ([document.documentElement, document.querySelector('#main .scroll')].some((n) => n.scrollWidth > n.clientWidth) ? 'too wide' : '')`); bad != "" {
			t.Errorf("%s: too small, too wide or without a name: %s", name, bad)
		}

		// The name, with the Enter key.
		chrome.Eval[any](p, `(document.querySelector('#name').value = '', null)`)
		p.Type("#name", "Notes, second try")
		p.Key("Enter")
		p.Sees("Renamed.")
		p.Until("the new name on top", `document.querySelector('#main h1').textContent === 'About: Notes, second try'`)
		lost.Store(true)
		p.Press("Rename")
		p.Sees("It was not changed.")
		lost.Store(false)

		// The model, about which a hook asks.
		choose := func(what, value string) {
			t.Helper()
			chrome.Eval[any](p, `(() => { const s = document.querySelector('#`+what+`'); s.value = '`+value+`'; s.form.requestSubmit(); return null; })()`)
		}
		choose("model", "standin-1-large")
		p.Sees("A hook asks: use the large one?")
		p.Until("the focus on the question", `document.activeElement.textContent === 'Yes, change it'`)
		p.Shot("about-asked-" + name)
		p.Press("Yes, change it")
		p.Sees("The next turn runs on standin-1-large. The hook has seen it.")

		// The effort goes with the next message, once.
		choose("effort", "xhigh")
		p.Sees("from your next message on")
		chrome.Eval[any](p, `(location.hash = '#/c/ses_done', null)`)
		p.Until("the conversation", `document.querySelector('textarea')`)
		p.Type("textarea", "Go on")
		p.Press("Send")
		p.Until("the turn", turn) // on the desk the list says "Working" too
		if got, _ := sent.Load().(string); !strings.Contains(got, `"effort":"xhigh"`) {
			t.Errorf("sent: %s", got)
		}
		p.Press("Stop")
		p.Sees("Stopped")
		p.Type("textarea", "Again")
		p.Press("Send")
		p.Until("the turn", turn) // on the desk the list says "Working" too
		if got, _ := sent.Load().(string); strings.Contains(got, "effort") {
			t.Errorf("sent again: %s", got)
		}
		p.Press("Stop")

		// One without permission checks has its name and its cost only.
		chrome.Eval[any](p, `(location.hash = '#/c/ses_hostile/about', null)`)
		p.Sees("not known for this model")
		if chrome.Eval[bool](p, `!!document.querySelector('#model, #effort')`) {
			t.Error("the model can be chosen where no message can be sent")
		}
		chrome.Eval[any](p, `(() => { const n = document.querySelector('#name'); location.hash = '#/c/ses_done/about'; return null; })()`)
		p.Sees("$1.83")
		chrome.Eval[any](p, `(() => { const n = document.querySelector('#name'); n.value = 'Release notes for 2.4'; n.form.requestSubmit(); return null; })()`)
		p.Sees("Renamed.")
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%s: %q", name, w)
		}
	}
}

// The plan of a conversation comes after its line to write in, and moves Send
// to the side. A press in just that moment went beside it.
func TestPressOnWhatMoves(t *testing.T) {
	p := chrome.Start(t).Desk()
	p.Go(pageLab(t, nil) + "#code=standin-code")
	p.Sees("Release notes for 2.4")
	chrome.Eval[any](p, `(() => {
		const b = document.createElement('button');
		b.textContent = 'Runaway';
		b.style = 'position: fixed; left: 600px; top: 300px; width: 90px; height: 44px; z-index: 9';
		b.onclick = () => { b.textContent = 'Caught'; };
		b.scrollIntoView = () => queueMicrotask(() => { b.style.left = '200px'; }); // it was measured, and moves
		document.body.append(b);
		return null;
	})()`)
	p.Press("Runaway")
	p.Sees("Caught")
}
