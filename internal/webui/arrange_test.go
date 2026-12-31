//go:build linux

package webui

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/test/chrome"
)

// Pinning and archiving, and the model and effort before the first message.
func TestArrangeAndBeginOnThePage(t *testing.T) {
	b := chrome.Start(t)
	list := `[...document.querySelectorAll('.list h2')].map((n) => n.textContent).join()`
	for name, p := range map[string]*chrome.Page{"phone": b.Phone(), "desk": b.Desk()} {
		var sent atomic.Value
		address := pageLab(t, func(_ http.ResponseWriter, r *http.Request) bool {
			if strings.HasSuffix(r.URL.Path, "/conversations") {
				sent.Store(bodyOf(r))
			}
			return false
		})
		p.Go(address + "#code=standin-code")
		p.Press("Release notes for 2.4")
		p.Press("⋯")
		p.Press("Pin")
		p.Sees("It stands on top of the list now.")
		p.Until("the way back", `[...document.querySelectorAll('.about button')].some((n) => n.textContent === 'Unpin' && n === document.activeElement)`)
		p.Shot("arrange-" + name)
		chrome.Eval[any](p, `(location.hash = '#/', null)`)
		p.Until("a part of its own", list+`.includes('Working,Pinned,Earlier')`)
		p.Shot("pinned-" + name)
		p.Press("Release notes for 2.4")
		p.Press("⋯")
		p.Press("Archive")
		p.Sees("It is out of the list now.")
		chrome.Eval[any](p, `(location.hash = '#/', null)`)
		p.Until("it is not in the list", `!`+list+`.includes('Pinned') && ![...document.querySelectorAll('.list a.row')].some((n) => n.textContent.includes('Release notes'))`)
		p.Press("Show 1 archived conversation")
		p.Until("it is still there", list+`.endsWith('Archived') && document.querySelector('.list ul:last-of-type a.row').textContent.includes('Release notes')`)
		p.Shot("archived-" + name)
		p.Press("Release notes for 2.4")
		p.Press("⋯")
		p.Press("Bring back")
		p.Sees("It is in the list again.")

		chrome.Eval[any](p, `(location.hash = '#/new', null)`)
		p.Until("what it begins with", `document.querySelector('.with summary')?.textContent.includes('standin-1')`)
		chrome.Eval[any](p, `(document.querySelector('.with').open = true, null)`)
		chrome.Eval[any](p, `(() => { for (const [id, v] of [['model', 'standin-1-large'], ['effort', 'high']]) { const s = document.getElementById(id); s.value = v; s.dispatchEvent(new Event('change')); } return null; })()`)
		if got := chrome.Eval[string](p, `[...document.querySelectorAll('#effort option')].map((o) => o.value).join()`); got != ",low,medium,high,xhigh" {
			t.Errorf("%s: the efforts of a model with a limit: %s", name, got)
		}
		p.Until("it says so", `document.querySelector('.with summary').textContent.includes('standin-1-large · high')`)
		p.Type("#first", "Write the changelog")
		p.Shot("begin-with-" + name)
		if wide := chrome.Eval[bool](p, `document.documentElement.scrollWidth > innerWidth`); wide {
			t.Errorf("%s: the page is too wide", name)
		}
		p.Press("Start")
		p.Until("it began", `location.hash.startsWith('#/c/')`)
		if got, _ := sent.Load().(string); !strings.Contains(got, `"model":"standin-1-large","effort":"high"`) {
			t.Errorf("%s: %s", name, got)
		}
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%s: %q", name, w)
		}
	}
}

// A new conversation whose own model the settings deny: the page names the one
// that it begins with instead, and sends it.
func TestBeginWithoutTheUsualModel(t *testing.T) {
	p := chrome.Start(t).Desk()
	var sent atomic.Value
	address := pageLab(t, func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/about") && r.URL.Query().Get("new") == "1" {
			reply(w, 200, obj{"provider": "standin", "models": []string{"standin-2", "standin-3"}, "efforts": []string{"low", "high"}, "most": obj{"standin-2": "low"}, "cost": obj{}})
			return true
		}
		if strings.HasSuffix(r.URL.Path, "/conversations") {
			sent.Store(bodyOf(r))
		}
		return false
	})
	p.Go(address + "#code=standin-code")
	p.Until("the list", `document.querySelector('.list a.row')`)
	chrome.Eval[any](p, `(location.hash = '#/new', null)`)
	p.Until("what it begins with", `document.querySelector('.with summary')?.textContent.includes('standin-2')`)
	if got := chrome.Eval[string](p, `[...document.querySelectorAll('#model option, #effort option')].map((o) => o.value).join()`); got != "standin-2,standin-3,,low" {
		t.Errorf("to choose from: %s", got)
	}
	p.Type("#first", "Write the changelog")
	p.Press("Start")
	p.Until("it began", `location.hash.startsWith('#/c/')`)
	if got, _ := sent.Load().(string); !strings.Contains(got, `"model":"standin-2"`) {
		t.Errorf("sent: %s", got)
	}
}
