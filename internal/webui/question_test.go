//go:build linux

package webui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/test/chrome"
)

// ask has a session ask a permission question.
func (s *standIn) ask(session, id, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asks = append(s.asks, obj{"approval_id": id, "task_id": "tsk_" + session, "session_id": session, "state": "pending", "kind": "question", "requested_at": now(), "questions": []obj{
		{"question": text, "header": "Permission", "kind": "permission", "multiSelect": false, "options": []obj{{"label": "Yes"}, {"label": "No (esc)", "comment": true}}}}})
	s.say(session, "question.asked", obj{"approval_id": id})
}

// A long permission question can be read whole before its choices, and what was
// said before it stays within reach. A short one stands where the line is.
func TestLongPermissionQuestion(t *testing.T) {
	b := chrome.Start(t)
	command := "OnlyBash wants to run:\n\n"
	for i := range 60 {
		command += fmt.Sprintf("rsync -a --delete build/part%02d/ deploy@files.example:/srv/www/part%02d/\n", i, i)
	}
	command += "\nDo you want to proceed?"
	// in is a script: whether an element is in the view of the conversation, whole.
	in := func(what string) string {
		return `(() => { const n = ` + what + `, v = document.querySelector('.scroll').getBoundingClientRect(); if (!n) return false; const r = n.getBoundingClientRect(); return r.height > 0 && r.top >= v.top - 1 && r.bottom <= v.bottom + 1; })()`
	}
	yes := `[...document.querySelectorAll('.ask button')].find((n) => n.textContent === 'Yes')`
	for name, p := range map[string]*chrome.Page{"phone": b.Phone(), "desk": b.Desk()} {
		s := newStandIn()
		p.Go(pageOf(t, s, nil) + "#code=standin-code")
		p.Press(first)
		p.Sees("The client gives up at the first error.")

		s.mu.Lock()
		s.say("ses_retry", "model.delta", obj{"turn": 2, "text": strings.Repeat("One more thing that was found.\n\n", 40) + "The end of what was said.\n\n"})
		s.mu.Unlock()
		p.Sees("The end of what was said.")

		s.ask("ses_retry", "apr_long", command)
		p.Until("the beginning of the question", in(`document.querySelector('.ask h2')`))
		p.Until("what was said before it", in(`[...document.querySelectorAll('.talk p')].findLast((n) => n.textContent === 'The end of what was said.')`))
		if chrome.Eval[bool](p, in(yes)) {
			t.Errorf("%s: one can say yes before the question was gone through", name)
		}
		p.Shot("question-" + name)
		if got := chrome.Eval[string](p, `(() => { const n = document.querySelector('.ask'), f = n.querySelector('.full'); return [n.scrollHeight > n.clientHeight + 1, f.scrollHeight > f.clientHeight + 1, f.textContent.includes('part59'), document.querySelector('.scroll').scrollWidth > innerWidth].join(); })()`); got != "false,false,true,false" {
			t.Errorf("%s: a part of it is cut or scrolls by itself: %s", name, got)
		}
		// Up to the beginning of the conversation, and back to the question.
		chrome.Eval[any](p, `(document.querySelector('.scroll').scrollTop = 0, null)`)
		p.Until("the first message", in(`document.querySelector('.you')`))
		p.Until("the way back", `document.querySelector('.down').checkVisibility() && document.querySelector('.down').textContent === 'The question ↓'`)
		p.Shot("before-the-question-" + name)
		p.Press("The question")
		p.Until("its beginning again", in(`document.querySelector('.ask h2')`))
		if chrome.Eval[bool](p, `document.querySelector('.down').checkVisibility()`) {
			t.Errorf("%s: the way to the question is offered at the question", name)
		}
		// News of the turn do not take the text away from who reads it.
		at := chrome.Eval[float64](p, `document.querySelector('.scroll').scrollTop`)
		s.mu.Lock()
		s.say("ses_retry", "model.delta", obj{"turn": 2, "text": "Meanwhile.\n"})
		s.mu.Unlock()
		p.Until("the news", `document.querySelector('.talk').innerText.includes('Meanwhile.')`)
		p.Until("the question where it was", in(`document.querySelector('.ask h2')`))
		if chrome.Eval[bool](p, in(yes)) {
			t.Errorf("%s: news went to the choices from %v", name, at)
		}
		chrome.Eval[any](p, `(document.querySelector('.scroll').scrollTop = 1e6, null)`)
		p.Until("the choices", in(yes))
		p.Shot("choices-" + name)
		// A page that is opened while it waits begins at its beginning, too.
		p.Reload()
		p.Until("its beginning after a reload", in(`document.querySelector('.within .ask h2')`))
		time.Sleep(300 * time.Millisecond)
		if chrome.Eval[bool](p, in(yes)) {
			t.Errorf("%s: a reload goes to the choices", name)
		}
		s.mu.Lock()
		s.say("ses_retry", "model.delta", obj{"turn": 2, "text": strings.Repeat("And more of it.\n\n", 40)})
		s.mu.Unlock()
		p.Until("more news", `document.querySelector('.talk').innerText.includes('And more of it.')`)
		time.Sleep(200 * time.Millisecond)
		p.Until("its beginning under the news", in(`document.querySelector('.ask h2')`))
		chrome.Eval[any](p, `(document.querySelector('.scroll').scrollTop = 1e6, null)`)
		p.Until("the choices after a reload", in(yes))
		// The one that waits behind it comes with its beginning, too.
		s.ask("ses_retry", "apr_next", strings.ReplaceAll(command, "files.example", "other.example"))
		time.Sleep(700 * time.Millisecond)
		p.Press("Yes")
		p.Until("the next one", `document.querySelector('.ask .full')?.textContent.includes('other.example')`)
		p.Until("its beginning", in(`document.querySelector('.ask h2')`))
		if chrome.Eval[bool](p, in(yes)) {
			t.Errorf("%s: yes to the next one is where yes to the first was", name)
		}
		chrome.Eval[any](p, `(document.querySelector('.scroll').scrollTop = 1e6, null)`)
		p.Until("the choices of the next one", in(yes))
		time.Sleep(700 * time.Millisecond)
		p.Press("Yes")
		p.Until("the end of the question", `!document.querySelector('.ask')`)

		s.ask("ses_retry", "apr_short", "OnlyBash wants to run:\n\ntouch made\n\nDo you want to proceed?")
		p.Until("a short one at the line", `document.querySelector('.foot .ask')`)
		p.Until("its choices", `(() => { const r = `+yes+`.getBoundingClientRect(); return r.bottom <= innerHeight; })()`)
		p.Shot("short-" + name)
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%s: %s", name, strings.Join(w, "\n"))
		}
	}
}
