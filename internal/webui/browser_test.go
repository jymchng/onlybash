//go:build linux

package webui

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/test/chrome"
	"github.com/jymchng/onlybash/test/lab"
)

// pageLab serves the page beside the stand-in. spoil can answer in place of
// the server.
func pageLab(t *testing.T, spoil func(w http.ResponseWriter, r *http.Request) bool) string {
	return pageOf(t, newStandIn(), spoil)
}

// pageOf is pageLab with a stand-in that the test goes on with.
func pageOf(t *testing.T, s *standIn, spoil func(w http.ResponseWriter, r *http.Request) bool) string {
	page := Handler()
	srv := lab.Serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if spoil != nil && spoil(w, r) {
			return
		}
		if strings.HasPrefix(r.URL.Path, "/web/") || strings.HasPrefix(r.URL.Path, "/v1/") {
			s.serve(w, r)
			return
		}
		page.ServeHTTP(w, r)
	}))
	return srv.URL + "/"
}

const first = "Retry logic for the upload client" // in the list of the stand-in

// The page says at once that it loads, whichever of its files is slow, and
// then what does not come. It never stays empty.
func TestAlwaysSaysThatItLoads(t *testing.T) {
	b := chrome.Start(t)
	for _, slow := range []string{"/app.css", "/boot.js", "/app.js", "/text.js", "/web/me", "/web/sign-in"} {
		hold := make(chan struct{})
		address := pageLab(t, func(_ http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path == slow {
				<-hold
			}
			return false
		})
		come := sync.OnceFunc(func() { close(hold) })
		t.Cleanup(come) // before the server's, which waits for its answers
		p := b.Phone()
		p.Go(address + "#code=standin-code")
		// Or the list already, when the slow file is not needed for it.
		p.Within(time.Second, slow+": a word within a second", `document.body && /loading|Signing in|Connecting|Retry logic/.test(document.body.innerText) && performance.getEntriesByName('first-contentful-paint').length`)
		if slow == "/app.js" || slow == "/web/sign-in" {
			p.Within(8*time.Second, slow+": that it takes long", `/takes longer|has not answered/.test(document.body.innerText)`)
			p.Shot("slow")
		}
		come()
		p.Sees(first)
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%s: %q", slow, w)
		}
	}
}

// A file that does not come is asked for again. The code stays in the address
// until the page has it.
func TestFilesThatDoNotCome(t *testing.T) {
	b := chrome.Start(t)
	broken := func(name string, times int32) (func(w http.ResponseWriter, r *http.Request) bool, *atomic.Int32) {
		n := &atomic.Int32{}
		return func(w http.ResponseWriter, r *http.Request) bool {
			if r.URL.Path != name || n.Add(1) > times {
				return false
			}
			if n.Load()%2 == 1 {
				panic(http.ErrAbortHandler) // the connection breaks
			}
			http.Error(w, "<h1>Bad gateway</h1>", http.StatusBadGateway) // a proxy's page
			return true
		}, n
	}
	for _, name := range []string{"/app.js", "/store.js"} {
		spoil, _ := broken(name, 2)
		p := b.Phone()
		p.Go(pageLab(t, spoil) + "#code=standin-code")
		p.Sees(first)
	}
	var off atomic.Bool
	spoil, n := broken("/list.js", 1<<30)
	p := b.Phone()
	p.Go(pageLab(t, func(w http.ResponseWriter, r *http.Request) bool { return !off.Load() && spoil(w, r) }) + "#code=standin-code")
	p.Sees("could not be loaded")
	p.Shot("did-not-load")
	time.Sleep(time.Second)
	if n.Load() > 12 {
		t.Errorf("asked %d times", n.Load())
	}
	if !chrome.Eval[bool](p, "location.hash === '#code=standin-code'") {
		t.Error("the code is lost")
	}
	off.Store(true)
	p.Press("Load it again")
	p.Sees(first)
}

// The answer to the sign-in is lost with a reload in its middle: the same tab
// goes on with the same code.
func TestReloadWhileSigningIn(t *testing.T) {
	b := chrome.Start(t)
	reached, hold := make(chan struct{}, 10), make(chan struct{})
	address := pageLab(t, func(_ http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/web/sign-in" {
			reached <- struct{}{}
			<-hold
		}
		return false
	})
	come := sync.OnceFunc(func() { close(hold) })
	t.Cleanup(come)
	p := b.Phone()
	p.Go(address + "#code=standin-code")
	<-reached
	if chrome.Eval[bool](p, "location.href.includes('code')") {
		t.Error("the code is in the address bar")
	}
	p.Reload()
	<-reached
	come()
	p.Sees(first)
	if chrome.Eval[bool](p, "JSON.stringify(sessionStorage).includes('standin-code')") {
		t.Error("the code is kept")
	}
}

// An address that was used in this browser opens the page: it is signed in.
func TestUsedAddressInASecondTab(t *testing.T) {
	b := chrome.Start(t)
	used := &atomic.Bool{}
	address := pageLab(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/web/sign-in" || used.CompareAndSwap(false, true) {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"bad_code","message":"This address is not good any more."}}`))
		return true
	})
	p := b.Phone()
	p.Go(address + "#code=standin-code")
	p.Sees(first)
	other := p.Beside()
	other.Go(address + "#code=standin-code")
	other.Sees(first)
	stranger := b.Phone()
	stranger.Go(address + "#code=standin-code")
	stranger.Sees("not good any more")
}

// The page says "signed out" when the server has done it, and not before.
func TestSignOutThatFails(t *testing.T) {
	b := chrome.Start(t)
	var tries atomic.Int32
	address := pageLab(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/web/sign-out" || tries.Add(1) > 2 {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"internal","message":"This browser is still signed in: the disk is full."}}`))
		return true
	})
	p := b.Phone()
	p.Go(address + "#code=standin-code")
	p.Sees(first)
	p.Press("Sign out")
	p.Sees("the disk is full")
	p.Shot("still-signed-in")
	p.Press("Back")
	p.Sees(first)
	p.Press("Sign out")
	p.Sees("the disk is full")
	p.Press("Try again")
	p.Sees("You are signed out")
	p.Reload()
	p.Sees("You are signed out")
}

// What a conversation changed: the files, and the lines of one.
func TestChangesPage(t *testing.T) {
	b := chrome.Start(t)
	address := pageLab(t, nil)
	p := b.Phone()
	p.Go(address + "#code=standin-code")
	p.Sees(first)
	open := func(id string) {
		t.Helper()
		chrome.Eval[any](p, `(document.querySelector('a.row[href="#/c/`+id+`"]').click(), null)`)
		p.Until("the way to the changes", `document.querySelector('#main a.side')`)
		chrome.Eval[any](p, `(document.querySelector('#main a.side').click(), null)`)
	}
	open("ses_done")
	p.Sees("4 files changed, 4 lines added, 2 lines removed.")
	p.Sees("May hold secrets")
	p.Sees("47.1 KB")
	p.Sees(`\u202egnp.exe`)
	if n := chrome.Eval[int](p, `document.querySelectorAll('.changes details').length`); n != 2 {
		t.Errorf("%d files can be opened, want 2", n)
	}
	// With the keyboard.
	chrome.Eval[any](p, `(document.querySelector('.changes summary').focus(), null)`)
	if at := chrome.Eval[string](p, `document.activeElement.innerText`); !strings.Contains(at, "docs/changes.md") || !strings.Contains(at, "3 lines added, 1 removed") {
		t.Errorf("the first that opens says %q", at)
	}
	p.Press("docs/changes.md")
	p.Sees("The archive can be searched")
	p.Shot("open")
	if n := chrome.Eval[int](p, `document.querySelectorAll('.diff .in').length`); n != 4 {
		t.Errorf("%d added lines", n)
	}
	if wide := chrome.Eval[bool](p, `document.querySelector('.scroll').scrollWidth > innerWidth`); wide {
		t.Error("it is wider than the phone")
	}
	if n := chrome.Eval[int](p, `document.querySelectorAll('main img, main svg, main iframe, main script, main [onerror]').length`); n > 0 {
		t.Errorf("%d elements were made of text", n)
	}
	// Back, and one that changed nothing, and one of which nothing is known.
	chrome.Eval[any](p, `(document.querySelector('#main a.back').click(), null)`)
	p.Until("the conversation", `document.querySelector('textarea')`)
	for id, want := range map[string]string{"ses_long": "No file has changed", "ses_failed": "The changes are not known: no turn"} {
		p.Go(address + "#/")
		p.Sees(first)
		open(id)
		p.Sees(want)
	}
	// While a turn runs, when its own files could not be looked at in time.
	for name, p := range map[string]*chrome.Page{"phone": p, "desk": p.BesideDesk()} {
		p.Go(address + "#/c/ses_retry/changes")
		p.Sees("1 file changed, 18 lines added, 2 lines removed.")
		p.Sees("What the turn that runs now changed is not in it yet")
		p.Shot("behind-" + name)
	}
	for _, bad := range p.Wrong() {
		t.Errorf("in the page: %s", bad)
	}
}

// Pictures are drawn anew, shown small before they go, and wait for the end of
// a turn that runs.
func TestPicturesOnThePage(t *testing.T) {
	b := chrome.Start(t)
	address := pageLab(t, nil)
	p := b.Phone()
	p.Go(address + "#code=standin-code")
	p.Sees(first)
	open := func(id string) {
		t.Helper()
		p.Go(address + "#/c/" + id)
		p.Until("the line to write in", `document.querySelector('form.line .add') && !document.querySelector('form.line').hidden`)
	}
	choose := func(n int, kind string) {
		t.Helper()
		chrome.Eval[any](p, fmt.Sprintf(`(async () => {
			const input = document.querySelector('form.line input[type=file]'), all = new DataTransfer();
			for (let i = 0; i < %d; i++) {
				const c = document.createElement('canvas');
				c.width = 3000; c.height = 1500;
				const g = c.getContext('2d'); g.fillStyle = ['teal', 'orange'][i %% 2]; g.fillRect(0, 0, 3000, 1500);
				const blob = %s;
				all.items.add(new File([blob], 'x', { type: blob.type }));
			}
			input.files = all.files;
			input.dispatchEvent(new Event('change'));
			return null;
		})()`, n, kind))
	}
	const jpeg = `await new Promise((done) => c.toBlob(done, 'image/jpeg'))`
	const waiting = `document.querySelectorAll('.foot .pictures li').length`
	open("ses_done")
	choose(2, jpeg)
	p.Until("two pictures", waiting+` === 2`)
	p.Shot("before")
	if wide := chrome.Eval[bool](p, `document.documentElement.scrollWidth > innerWidth`); wide {
		t.Error("it is wider than the phone")
	}
	if names := chrome.Eval[string](p, `[...document.querySelectorAll('.foot .pictures button')].map((b) => b.getAttribute('aria-label')).join()`); names != "Remove picture 1,Remove picture 2" {
		t.Errorf("the buttons are called %q", names)
	}
	chrome.Eval[any](p, `(document.querySelector('.foot .pictures button').click(), null)`)
	p.Until("one picture", waiting+` === 1`)
	if on := chrome.Eval[string](p, `document.activeElement.getAttribute('aria-label')`); on != "Remove picture 1" {
		t.Errorf("the focus is on %q", on)
	}
	chrome.Eval[any](p, `(document.querySelector('form.line').requestSubmit(), null)`)
	p.Until("the message with its picture", `document.querySelector('.you .pictures canvas') && `+waiting+` === 0`)
	p.Shot("sent")
	// No picture at all, and too many.
	choose(1, `new Blob(['<svg onload="1">'], { type: 'image/svg+xml' })`)
	p.Sees("This file is no picture")
	choose(12, jpeg)
	p.Sees("At most 10 pictures")
	p.Until("ten pictures", waiting+` === 10`)
	// While a turn runs they wait, and come back when they are taken back.
	open("ses_retry")
	p.Until("the turn that runs", `document.querySelector('.state:not([hidden])')`)
	choose(1, jpeg)
	p.Until("one picture", waiting+` === 1`)
	chrome.Eval[any](p, `(document.querySelector('form.line').requestSubmit(), null)`)
	p.Sees("goes when the turn is over")
	p.Shot("waits")
	for _, bad := range p.Wrong() {
		t.Errorf("in the page: %s", bad)
	}
}

func TestNewConversationOnThePage(t *testing.T) {
	b := chrome.Start(t)
	address := pageLab(t, nil)
	p := b.Phone()
	p.Go(address + "#code=standin-code")
	p.Sees(first)
	chrome.Eval[any](p, `(document.querySelector('#list a[href="#/new"]').click(), null)`)
	p.Until("the folders", `document.querySelectorAll('.new input[type=radio]').length === 2`)
	p.Sees("It begins in manual mode")
	if title := chrome.Eval[string](p, "document.title"); !strings.Contains(title, "New conversation") {
		t.Errorf("the title is %q", title)
	}
	chrome.Eval[any](p, `(document.querySelectorAll('.new input[type=radio]')[1].click(), null)`)
	p.Sees("The last one there had --disallowedTools, --settings")
	p.Shot("folders")
	if wide := chrome.Eval[bool](p, `document.querySelector('.scroll').scrollWidth > innerWidth`); wide {
		t.Error("it is wider than the phone")
	}
	write := func(text string) {
		chrome.Eval[any](p, fmt.Sprintf(`(document.querySelector('#first').value = %q, document.querySelector('.new form').requestSubmit(), null)`, text))
	}
	write("too often")
	p.Sees("This did not begin.")
	if kept := chrome.Eval[string](p, `document.querySelector('#first').value`); kept != "too often" {
		t.Errorf("the field has %q", kept)
	}
	write("go")
	p.Until("the conversation", `location.hash === '#/c/ses_retry' && document.querySelector('form.line')`)
	for _, bad := range p.Wrong() {
		if !strings.Contains(bad, "409") {
			t.Errorf("in the page: %s", bad)
		}
	}
}
