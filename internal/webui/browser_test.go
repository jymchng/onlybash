//go:build linux

package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/test/chrome"
)

// pageLab serves the page beside the stand-in. spoil can answer in place of
// the server.
func pageLab(t *testing.T, spoil func(w http.ResponseWriter, r *http.Request) bool) string {
	s, page := newStandIn(), Handler()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if spoil != nil && spoil(w, r) {
			return
		}
		if strings.HasPrefix(r.URL.Path, "/web/") || strings.HasPrefix(r.URL.Path, "/v1/") {
			s.serve(w, r)
			return
		}
		page.ServeHTTP(w, r)
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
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
