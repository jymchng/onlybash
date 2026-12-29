//go:build linux

package webui

import (
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/test/chrome"
)

// The search over the conversations: what it finds, what it says when it finds
// nothing or does not work, and the way through it with the keys alone.
func TestSearchOnThePage(t *testing.T) {
	b := chrome.Start(t)
	var how atomic.Value
	how.Store("")
	address := pageLab(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/web/search" {
			return false
		}
		switch how.Load() {
		case "lost":
			panic(http.ErrAbortHandler)
		case "old":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"old_daemon","message":"The daemon cannot search."}}`))
			return true
		}
		return false
	})
	const field, focus = "input[type=search]", "document.activeElement.matches('input[type=search]')"
	for name, p := range map[string]*chrome.Page{"phone": b.Phone(), "desk": b.Desk()} {
		p.Go(address + "#code=standin-code")
		p.Sees(first)
		look := func(words string) {
			t.Helper()
			chrome.Eval[any](p, `(() => { const f = document.querySelector('`+field+`'); f.value = ''; return null; })()`)
			p.Type(field, words)
		}

		// By the name and by what was said; one that the list does not have.
		look("ports of")
		p.Sees("1 conversation found.")
		p.Sees("Ports of the test servers")
		p.Gone(first)
		look("find: and")
		p.Gone("Ports of the test servers")
		look("find:")
		p.Sees("OnlyBash: 1. Search in the archive")
		p.Until("what matched is marked", `[...document.querySelectorAll('mark')].some((n) => n.textContent.toLowerCase() === 'find:')`)
		p.Shot("search-" + name)
		if n := chrome.Eval[int](p, `[...document.querySelectorAll('.list a.row, .list button, .list input')].filter((n) => n.checkVisibility() && (n.getBoundingClientRect().height < 43.5 || n.getBoundingClientRect().right > innerWidth)).length + (document.documentElement.scrollWidth > innerWidth ? 100 : 0)`); n > 0 {
			t.Errorf("%s: %d things are too small or too wide", name, n)
		}

		// With the keys: down to what was found, up again, and into it.
		p.Key("ArrowDown")
		p.Until("the first row", `document.activeElement.matches('a.row')`)
		p.Key("ArrowUp")
		p.Until("the field again", focus)
		p.Key("ArrowDown")
		p.Key("Enter")
		p.Sees("The archive can be")
		p.Until("the focus is in the conversation", `document.activeElement.matches('h1')`)
		chrome.Eval[any](p, `(location.hash = '#/', null)`)
		p.Sees("OnlyBash: 1. Search in the archive") // it is still there
		p.Until("the focus is where it was", `document.activeElement.matches('a.row')`)

		// Not all of them, none, and hostile words.
		look("client")
		p.Sees("could not be read.")
		p.Sees("Only the newest")
		look(`<img src=x onerror="x">`)
		p.Sees("No conversation has “<img src=x")
		p.Shot("search-none-" + name)

		// It does not work.
		how.Store("old")
		look("uploads")
		p.Sees("The daemon cannot search.")
		how.Store("lost")
		p.Press("Try again")
		p.Sees("cannot be reached")
		p.Shot("search-lost-" + name)
		how.Store("")
		p.Press("Try again")
		p.Sees("Uploads fail on a bad connection")

		// Escape brings the list back.
		p.Until("the focus is in the field", focus)
		p.Key("Escape")
		p.Sees("Release notes for 2.4")
		p.Gone("found.")
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%s: %q", name, w)
		}
	}
}
