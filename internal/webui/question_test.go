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
	yes := obj{"label": "Yes"}
	if strings.Contains(text, "--delete build/ ") {
		yes["confirm"] = "Let it run?"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asks = append(s.asks, obj{"approval_id": id, "task_id": "tsk_" + session, "session_id": session, "state": "pending", "kind": "question", "requested_at": now(), "questions": []obj{
		{"question": text, "header": "Permission", "kind": "permission", "multiSelect": false, "options": []obj{yes, {"label": "No (esc)", "comment": true}}}}})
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

// A finger on its way to a choice of a long question meets that choice: news
// above leave it where it is, and a tap just after it moved does not count.
func TestTapOnALongQuestion(t *testing.T) {
	b := chrome.Start(t)
	asking := func(lines int) string {
		return "OnlyBash wants to run:\n\n" + strings.Repeat("rsync -a --delete build/ deploy@files.example:/srv/www/\n", lines) + "\nDo you want to proceed?"
	}
	const script = `(Object.assign(window, {
		named: (what) => [...document.querySelectorAll('.ask button')].find((n) => n.textContent === what),
		view: document.querySelector('.scroll'),
		// places is where the choices are in the window.
		places: () => [...document.querySelectorAll('.ask .choices button')].map((n) => { const r = n.getBoundingClientRect(); return [n.textContent, r.x + r.width / 2, r.y + r.height / 2]; }),
		// missed are those that a tap at their old place does not reach.
		missed: () => before.filter(([what, x, y]) => y < view.getBoundingClientRect().bottom - 2 && document.elementFromPoint(x, y)?.closest('button')?.textContent !== what).map(([what]) => what).join(),
	}), null)`
	const settled = 700 * time.Millisecond // a tap counts again
	for name, p := range map[string]*chrome.Page{"phone": b.Phone(), "desk": b.Desk()} {
		s := newStandIn()
		p.Go(pageOf(t, s, nil) + "#code=standin-code")
		p.Press(first)
		p.Sees("The client gives up at the first error.")
		do := func(code string) { t.Helper(); chrome.Eval[any](p, "("+code+", null)") }
		is := func(code string) bool { t.Helper(); return chrome.Eval[bool](p, code) }
		says := func(text string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.say("ses_retry", "model.delta", obj{"turn": 2, "text": text})
		}
		chrome.Eval[any](p, script)
		says(strings.Repeat("Something that was found.\n\n", 40))
		p.Sees("Something that was found.")

		n := 0
		for _, second := range []bool{false, true} {
			for _, from := range []int{30, 60} {
				n++
				at := fmt.Sprintf("%s, %d px from the end, second step %v", name, from, second)
				id, news := fmt.Sprintf("apr_%d", n), fmt.Sprintf("News number %d.", n)
				s.ask("ses_retry", id, asking(60))
				p.Until("the question", `document.querySelector('.within .ask')`)
				if second {
					time.Sleep(settled)
					do(`named('Yes').click()`)
					p.Until("the second question", `named('Back')`)
				}
				do(fmt.Sprintf(`view.scrollTop = view.scrollHeight - view.clientHeight - %d`, from))
				time.Sleep(settled)
				do(`window.before = places()`)
				says(news + "\n\n")
				p.Until("the news", `document.querySelector('.talk').innerText.includes('`+news+`')`)
				if missed := chrome.Eval[string](p, `missed()`); missed != "" {
					t.Errorf("%s: news moved %s", at, missed)
				}
				time.Sleep(100 * time.Millisecond)
				if missed := chrome.Eval[string](p, `missed()`); missed != "" {
					t.Errorf("%s: a moment after the news %s moved", at, missed)
				}
				s.mu.Lock()
				s.answered(id)
				s.mu.Unlock()
				p.Until("the end of the question", `!document.querySelector('.ask')`)
			}
		}

		// More room below moves the choices down: a tap just then is too early.
		// So is one just after the first tap.
		s.ask("ses_retry", "apr_room", asking(60))
		p.Until("the question", `document.querySelector('.within .ask')`)
		do(`document.querySelector('.foot').style.paddingTop = '90px'`)
		time.Sleep(100 * time.Millisecond)
		do(`view.scrollTop = view.scrollHeight`)
		time.Sleep(settled)
		do(`window.before = places(), document.querySelector('.foot').style.paddingTop = ''`)
		if is(`(named('Yes').click(), !!named('Back'))`) {
			t.Errorf("%s: a tap counts while the choices move", name)
		}
		if !is(`before[0][2] + 50 < places()[0][2]`) {
			t.Errorf("%s: the choices did not move", name)
		}
		time.Sleep(200 * time.Millisecond)
		if is(`(named('Yes').click(), !!named('Back'))`) {
			t.Errorf("%s: a tap counts just after the choices moved", name)
		}
		time.Sleep(settled)
		// The person's own scrolling is no such move.
		do(`view.scrollTop -= 20`)
		if !is(`(named('Yes').click(), !!named('Back'))`) {
			t.Errorf("%s: a tap after scrolling does not count", name)
		}
		do(`named('Yes').click()`)
		time.Sleep(200 * time.Millisecond)
		if !is(`!!named('Back')`) {
			t.Errorf("%s: two taps at once are an answer", name)
		}
		time.Sleep(settled)
		do(`named('Yes').click()`)
		p.Until("the end of the question", `!document.querySelector('.ask')`)

		// The way back to a question whose choices are in view at once.
		lines := map[string]int{"phone": 3, "desk": 9}[name] // more than half of the page, and it has room
		s.ask("ses_retry", "apr_back", asking(lines))
		p.Until("the question", `document.querySelector('.within .ask')`)
		time.Sleep(settled)
		do(`view.scrollTop = 0`)
		p.Until("the way back", `document.querySelector('.down').checkVisibility()`)
		do(`document.querySelector('.down').click()`)
		if is(`named('No').getBoundingClientRect().bottom > view.getBoundingClientRect().bottom`) {
			t.Errorf("%s: the choices are not in view", name)
		}
		do(`named('No').click()`)
		time.Sleep(200 * time.Millisecond)
		if !is(`!!document.querySelector('.ask')`) {
			t.Errorf("%s: a second tap on the way back is an answer", name)
			continue
		}
		time.Sleep(settled)
		do(`named('No').click()`)
		p.Until("the end of the question", `!document.querySelector('.ask')`)
		if w := p.Wrong(); len(w) > 0 {
			t.Errorf("%s: %s", name, strings.Join(w, "\n"))
		}
	}
}
