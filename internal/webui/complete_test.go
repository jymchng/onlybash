//go:build linux

package webui

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/test/chrome"
)

// Files after an @, with the keys on a desk and with a finger on a phone.
func TestFilesAfterAtOnThePage(t *testing.T) {
	b := chrome.Start(t)
	var broken atomic.Bool
	var sent atomic.Value
	address := pageLab(t, func(w http.ResponseWriter, r *http.Request) bool {
		if broken.Load() && strings.HasSuffix(r.URL.Path, "/files") {
			http.Error(w, `{"error":{"code":"x","message":"The daemon is away."}}`, http.StatusBadGateway)
			return true
		}
		if strings.HasSuffix(r.URL.Path, "/send") || strings.HasSuffix(r.URL.Path, "/conversations") {
			sent.Store(bodyOf(r))
		}
		return false
	})
	shown := `!document.querySelector('.offers').hidden && document.querySelectorAll('.offered li').length`
	for name, p := range map[string]*chrome.Page{"phone": b.Phone(), "desk": b.Desk()} {
		p.Go(address + "#code=standin-code")
		p.Press("Release notes for 2.4")
		p.Until("the line", `document.querySelector('#line')`)
		p.Type("#line", "Look at @upl")
		p.Until("two files", shown+` === 2`)
		p.Until("the first is the chosen one, for a screen reader too", `document.getElementById(document.querySelector('#line').getAttribute('aria-activedescendant'))?.getAttribute('aria-selected') === 'true'`)
		p.Shot("files-" + name)
		if bad := chrome.Eval[string](p, `[...document.querySelectorAll('.offered li')].filter((n) => n.getBoundingClientRect().height < 43.5 || n.getBoundingClientRect().right > innerWidth).map((n) => n.outerHTML).join() + (document.documentElement.scrollWidth > innerWidth ? 'too wide' : '')`); bad != "" {
			t.Errorf("%s: %s", name, bad)
		}
		want := "Look at @internal/upload_test.go "
		if name == "phone" {
			chrome.Eval[any](p, `(document.querySelectorAll('.offered li')[1].click(), null)`)
		} else {
			p.Key("ArrowDown")
			p.Key("Enter")
		}
		p.Until("the file is in the line", `document.querySelector('#line').value === '`+want+`' && document.querySelector('.offers').hidden && document.activeElement.id === 'line'`)
		p.Type("#line", "and @my")
		p.Until("one file", shown+` === 1`)
		p.Key("Tab")
		p.Until("in quotes", `document.querySelector('#line').value.endsWith('and @"my notes.txt" ')`)

		// Nothing fits, it cannot be read, and Escape.
		p.Type("#line", "@zzz")
		p.Sees("No file here fits “zzz”.")
		broken.Store(true)
		p.Type("#line", "z")
		p.Sees("The files could not be read. The daemon is away.")
		p.Shot("files-not-" + name)
		p.Key("Escape")
		p.Until("it is away", `document.querySelector('.offers').hidden`)
		broken.Store(false)

		// A pasted text names no file.
		chrome.Eval[any](p, `(() => {
			const f = document.querySelector('#line'), d = new DataTransfer(), text = 'said @internal/upload.go';
			f.value = f.value.replace('@zzzz', '');
			d.setData('text/plain', text);
			f.dispatchEvent(new ClipboardEvent('paste', { clipboardData: d, bubbles: true }));
			f.value += text + ' ';
			f.dispatchEvent(new Event('input', { bubbles: true }));
			f.form.requestSubmit();
			return null;
		})()`)
		p.Until("sent", `document.querySelector('#line').value === ''`)
		p.Sees("said @internal/upload.go")
		p.Until("it is sent", `!document.body.textContent.includes('Sending…')`)
		if got, _ := sent.Load().(string); !strings.Contains(got, `"mentions":["internal/upload_test.go","my notes.txt"]`) {
			t.Errorf("%s: %s", name, got)
		}

		chrome.Eval[any](p, `(location.hash = '#/new', null)`)
		p.Type("#first", "@read")
		p.Until("one file for a new conversation", shown+` === 1`)
		p.Shot("files-new-" + name)
		p.Key("Enter")
		p.Until("the name", `document.querySelector('#first').value === '@README.md '`)
		if w := p.Wrong(); len(w) > 0 && !strings.Contains(strings.Join(w, " "), "502") {
			t.Errorf("%s: %q", name, w)
		}
	}
}
