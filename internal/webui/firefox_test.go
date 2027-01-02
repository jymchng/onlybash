//go:build linux

package webui

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/test/firefox"
)

// The way through the page in Firefox: signing in, reading, writing, an
// answer, a long question, the changes, and what is about a conversation. The
// other tests of the page run in Chrome.
func TestPageInFirefox(t *testing.T) {
	p := firefox.Start(t)
	var sent atomic.Value
	s := newStandIn()
	address := pageOf(t, s, func(_ http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/send") {
			sent.Store(bodyOf(r))
		}
		return false
	})
	to := func(hash string) { t.Helper(); firefox.Eval[any](p, `(location.hash = '`+hash+`', null)`) }
	narrow := func(where string) {
		t.Helper()
		if got := firefox.Eval[string](p, `[document.documentElement.scrollWidth, innerWidth].join(' of ')`); firefox.Eval[bool](p, `document.documentElement.scrollWidth > innerWidth`) {
			t.Errorf("%s is too wide: %s", where, got)
		}
	}
	for _, size := range []struct {
		name string
		w, h int
	}{{"phone", 390, 844}, {"desk", 1280, 800}} {
		p.Size(size.w, size.h)
		if size.name == "phone" {
			p.Go(address + "#code=standin-code")
		} else {
			to("#/")
		}
		p.Sees(first)
		// What the page's own code throws is an error here, too.
		firefox.Eval[any](p, `(document.documentElement.dataset.wrong = '', addEventListener('error', (e) => { document.documentElement.dataset.wrong += e.message + '\n'; }), addEventListener('unhandledrejection', (e) => { document.documentElement.dataset.wrong += e.reason + '\n'; }), null)`)
		narrow("the list")
		p.Shot("list-" + size.name)

		p.Press(first)
		p.Sees("The client gives up at the first error.")
		text := "Try three times, " + size.name + "\nand then say so."
		firefox.Eval[any](p, `(document.querySelector('#line').focus(), null)`)
		p.Type("#line", strings.Split(text, "\n")[0])
		one := firefox.Eval[float64](p, `document.querySelector('#line').offsetHeight`)
		firefox.Eval[any](p, `(() => { const n = document.querySelector('#line'); n.value += '\nand then say so.\nThat is all.'; n.dispatchEvent(new Event('input', { bubbles: true })); return null; })()`)
		if now := firefox.Eval[float64](p, `document.querySelector('#line').offsetHeight`); now <= one {
			t.Errorf("%s: the message line does not grow with its text: %v, %v", size.name, one, now)
		}
		narrow("the conversation")
		p.Shot("talk-" + size.name)
		p.Press("Send")
		p.Sees("It is read after the present step.")
		if got, _ := sent.Load().(string); !strings.Contains(got, "Try three times, "+size.name) {
			t.Errorf("%s: sent %s", size.name, got)
		}

		p.Type("#line", "Look at @upl")
		p.Until("two files", `document.querySelectorAll('.offered li').length === 2`)
		p.Shot("files-" + size.name)
		p.Type("#line", firefox.Enter)
		p.Until("the file is in the line", `document.querySelector('#line').value === 'Look at @internal/upload.go '`)
		firefox.Eval[any](p, `(document.querySelector('#line').value = '', null)`)

		// A long question begins with its beginning, and news above leave its choices where they are.
		id, news := "apr_"+size.name, "News for the "+size.name+"."
		s.ask("ses_retry", id, "OnlyBash wants to run:\n\n"+strings.Repeat("rsync -a --delete build/ deploy@files.example:/srv/www/\n", 60)+"\nDo you want to proceed?")
		const yes = `[...document.querySelectorAll('.ask button')].find((n) => n.textContent === 'Yes').getBoundingClientRect()`
		p.Until("the question", `document.querySelector('.within .ask')`)
		p.Until("its beginning", `document.querySelector('.ask h2').getBoundingClientRect().top >= 0`)
		if firefox.Eval[bool](p, yes+`.top < document.querySelector('.scroll').getBoundingClientRect().bottom`) {
			t.Errorf("%s: one can say yes before the question was gone through", size.name)
		}
		p.Shot("long-question-" + size.name)
		firefox.Eval[any](p, `(() => { const v = document.querySelector('.scroll'); v.scrollTop = v.scrollHeight - v.clientHeight - 30; return null; })()`)
		time.Sleep(200 * time.Millisecond) // the page has seen the scrolling
		before := firefox.Eval[float64](p, yes+`.top`)
		s.mu.Lock()
		s.say("ses_retry", "model.delta", obj{"turn": 2, "text": news + "\n\n"})
		s.mu.Unlock()
		p.Until("the news", `document.querySelector('.talk').innerText.includes('`+news+`')`)
		time.Sleep(200 * time.Millisecond)
		if now := firefox.Eval[float64](p, yes+`.top`); now < before-2 || now > before+2 {
			t.Errorf("%s: news moved the choices from %v to %v", size.name, before, now)
		}
		p.Shot("choices-" + size.name)
		s.mu.Lock()
		s.answered(id)
		s.mu.Unlock()
		p.Until("the end of the question", `!document.querySelector('.ask')`)

		to("#/c/ses_done/changes")
		p.Press("docs/changes.md")
		p.Sees("The archive can be searched")
		narrow("the changes")
		p.Shot("changes-" + size.name)
		to("#/c/ses_done/about")
		p.Sees("Cost so far")
		narrow("about")

		if size.name == "phone" {
			to("#/c/ses_plan")
			p.Sees("Which database shall I use?")
			p.Shot("question-" + size.name)
			time.Sleep(700 * time.Millisecond) // a tap before that does not count
			p.Press("PostgreSQL")
			p.Press("Send the answers")
			p.Until("the end of the question", `!document.querySelector('.ask')`)
		}
		if got := firefox.Eval[string](p, `document.documentElement.dataset.wrong`); got != "" {
			t.Errorf("%s: %s", size.name, got)
		}
	}
}
