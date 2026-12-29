//go:build linux

package webui

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/test/chrome"
)

// The plan and the tasks: folded above the message line on a phone, beside the
// answer on a desk, there after the turn and after a reload.
func TestPlanBesideTheAnswer(t *testing.T) {
	b := chrome.Start(t)
	var broken atomic.Bool
	address := pageLab(t, func(w http.ResponseWriter, r *http.Request) bool {
		if broken.Load() && strings.HasSuffix(r.URL.Path, "/plan") {
			http.Error(w, `{"error":{"code":"x","message":"The daemon is away."}}`, http.StatusBadGateway)
			return true
		}
		return false
	})
	for name, p := range map[string]*chrome.Page{"phone": b.Phone(), "desk": b.Desk()} {
		p.Go(address + "#code=standin-code")
		p.Press("Release notes for 2.4")
		p.Sees("Tasks: 1 of 2 done")
		p.Sees("Plan, approved")
		if name == "phone" {
			p.Gone("Read what changed")
			p.Press("Tasks: 1 of 2 done")
			p.Sees("scout")
			p.Shot("plan-tasks-" + name)
			p.Press("Tasks: 1 of 2 done")
			p.Press("Plan, approved")
		} else if !chrome.Eval[bool](p, `document.querySelector('.beside').getBoundingClientRect().left >= document.querySelector('.scroll').getBoundingClientRect().right - 1`) {
			t.Error("the plan is not beside the answer")
		}
		p.Sees("Read docs/changes.md")
		p.Shot("plan-" + name)
		if n := chrome.Eval[int](p, `document.querySelectorAll('.beside img, .beside script').length + (document.documentElement.scrollWidth > innerWidth ? 100 : 0)`); n > 0 {
			t.Errorf("%s: markup, or too wide: %d", name, n)
		}
		chrome.Eval[any](p, `(location.hash = '#/c/ses_retry', null)`)
		p.Sees("Tasks: 1 of 3 done") // of the stream
		broken.Store(true)
		chrome.Eval[any](p, `(location.hash = '#/c/ses_done', null)`)
		p.Sees("The plan and the tasks could not be read.")
		p.Shot("plan-not-read-" + name)
		broken.Store(false)
		p.Press("Try again")
		p.Sees("Plan, approved")
		chrome.Eval[any](p, `(location.hash = '#/c/ses_failed', null)`)
		p.Gone("Plan, approved")
		p.Until("nothing where there is none", `document.querySelector('.beside').hidden`)
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%s: %q", name, w)
		}
	}
}
