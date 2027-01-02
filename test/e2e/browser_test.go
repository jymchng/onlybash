//go:build e2e && linux

package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jymchng/onlybash/test/chrome"
)

var signInAddress = regexp.MustCompile(`https?://\S+/#code=\w+`)

// link is the address that `onlybash web` or `onlybash web link` printed.
func (p *terminal) link() (address string) {
	p.t.Helper()
	p.until("no address to sign in with", func(string) bool { address = signInAddress.FindString(p.unbroken()); return address != "" })
	return address
}

// The browser UI as a person has it: the real program, `onlybash web` beside
// it, and Chrome at the size of a phone.
func TestBrowserUI(t *testing.T) {
	t.Parallel()
	b := chrome.Start(t)
	w := newWalk(t)
	p := w.open(100, "--permission-mode", "manual")
	p.wait(ready)
	p.say("tell a story")
	p.wait("Wednesday's celebration.")
	web := w.open(160, "web", "--addr", "127.0.0.1:0")
	address := web.link()
	base, _, _ := strings.Cut(address, "#")

	page := b.Phone()
	say := func(text string) { t.Helper(); page.Type("textarea", text); page.Press("Send") }
	times := func(text string) int {
		return chrome.Eval[int](page, `[...document.querySelectorAll('.you')].filter((n) => n.innerText.includes("`+text+`")).length`)
	}
	yes := func() { // a finger that is there already presses nothing
		t.Helper()
		page.Sees("Do you want to proceed?")
		time.Sleep(700 * time.Millisecond)
		page.Press("Yes")
	}

	// Nor is the second tap one with the first.
	letItRun := func() {
		t.Helper()
		page.Sees("Let it run?")
		time.Sleep(700 * time.Millisecond)
		page.Press("Yes")
	}

	// The address works once and leaves the address bar.
	page.Go(address)
	page.Sees("tell a story")
	if at := chrome.Eval[string](page, "location.href"); strings.Contains(at, "code") {
		t.Errorf("the code is still in %s", at)
	}
	page.Shot("list")
	other := b.Phone()
	other.Go(address)
	other.Sees("works once")

	// A conversation, and a turn while it runs.
	page.Until("the conversation", `document.querySelector('a.row')`)
	chrome.Eval[any](page, `(document.querySelector('a.row').click(), null)`)
	page.Sees("Wednesday's celebration.")
	p.say("slow 25")
	page.Sees("word5")
	if strings.Contains(chrome.Eval[string](page, "document.body.innerText"), "word25") {
		t.Error("the answer came in one piece")
	}
	say("said while it runs")
	page.Sees("You said: ")
	page.Shot("live")
	if n := times("said while it runs"); n != 1 {
		t.Errorf("a message to a turn that runs is there %d times", n)
	}
	p.waitStill()

	// A message is a turn in the terminal.
	say("hello from the phone")
	p.wait("You said: hello from the phone")
	page.Sees("You said: hello from the phone")

	// The commands are the terminal's own; what needs a terminal says so.
	say("/permissions")
	page.Sees("/permissions is for the terminal.")
	chrome.Eval[any](page, `(document.querySelector('#line').value = '', null)`)
	say("/btw what is this")
	page.Until("the answer beside the conversation", `document.querySelector('.sidenote .answer:not(:has(.dim))')?.innerText.includes('You said: what is this')`)
	page.Shot("beside")
	if strings.Contains(p.screen(), "what is this") {
		t.Error("the side question joined the conversation")
	}

	// Nothing runs before the second tap.
	made := filepath.Join(w.project, "made")
	chrome.Eval[any](page, `(navigator.vibrate = () => { window.felt = (window.felt || 0) + 1; return true; }, null)`)
	p.say("run: touch made")
	yes()
	page.Sees("Let it run?")
	page.Shot("second-tap")
	if _, err := os.Stat(made); err == nil {
		t.Error("it ran after the first tap")
	}
	letItRun()
	if n := chrome.Eval[int](page, `window.felt || 0`); n != 1 {
		t.Errorf("the phone vibrated %d times for one question", n)
	}
	p.wait("The command is done.")
	if _, err := os.Stat(made); err != nil {
		t.Error(err)
	}
	p.waitStill()

	// What it changed.
	p.say("run: echo KEY=sesame > .env; echo hello > made")
	yes()
	letItRun()
	page.Gone("Let it run?")
	p.waitStill()
	chrome.Eval[any](page, `(document.querySelector('#main a.side').click(), null)`)
	page.Sees("2 files changed, 1 line added, 0 lines removed.")
	page.Sees("May hold secrets")
	page.Press("made")
	page.Sees("+hello")
	page.Shot("changes")
	if strings.Contains(chrome.Eval[string](page, "document.body.innerText"), "sesame") {
		t.Error("the page shows what is in .env")
	}
	chrome.Eval[any](page, `(document.querySelector('#main a.back').click(), null)`)
	page.Until("the conversation again", `document.querySelector('textarea')`)

	// A picture goes to the model, and does not stay behind.
	chrome.Eval[any](page, `(async () => {
		const c = document.createElement('canvas'), all = new DataTransfer(), input = document.querySelector('form.line input[type=file]');
		c.width = 800; c.height = 600;
		const g = c.getContext('2d'); g.fillStyle = 'teal'; g.fillRect(0, 0, 800, 600);
		all.items.add(new File([await new Promise((done) => c.toBlob(done, 'image/jpeg'))], 'IMG_0001.jpg', { type: 'image/jpeg' }));
		input.files = all.files;
		input.dispatchEvent(new Event('change'));
		return null;
	})()`)
	page.Until("the picture", `document.querySelector('.foot .pictures li')`)
	say("look at this")
	page.Sees("I see 1 of them.")
	page.Shot("picture")
	p.wait("I see 1 of them.")
	p.waitStill()
	if left, _ := os.ReadDir(filepath.Join(w.dir, "home", ".onlybash", "pasted")); len(left) > 0 {
		t.Errorf("%d pictures were left behind", len(left))
	}

	// A question of the agent.
	p.say("ask: Which color?")
	page.Sees("Send the answer") // its words are in the prompt as well
	time.Sleep(700 * time.Millisecond)
	page.Press("Blue")
	page.Press("Send the answer")
	p.wait("You chose blue.")
	p.waitStill()

	// The mode of the terminal holds for what the page sends.
	p.keys("BTab")
	p.wait("accept edits on")
	time.Sleep(time.Second) // the terminal has told the daemon
	say("run: touch in-accept-edits")
	page.Until("no question in accept edits", `(document.body.innerText.match(/The command is done/g) || []).length > 2`)
	if _, err := os.Stat(filepath.Join(w.project, "in-accept-edits")); err != nil {
		t.Error(err)
	}
	p.waitStill()
	for range 6 {
		if strings.Contains(p.settled(), "manual mode on") {
			break
		}
		p.keys("BTab")
		time.Sleep(300 * time.Millisecond)
	}
	p.wait("manual mode on")

	// Stop.
	p.say("slow 600")
	page.Sees("word7")
	page.Press("Stop")
	p.wait("Interrupted")
	p.waitStill()

	// Text of a command is text.
	p.say(`run: echo '<img src=x onerror=alert(1)><script>document.title="owned"</script>' > "<img src=x onerror=alert(2)>"`)
	yes()
	letItRun()
	page.Gone("Let it run?")
	page.Sees("onerror=alert(2)")
	if n := chrome.Eval[int](page, `document.querySelectorAll('img, svg, iframe, base, script:not([src]), [onerror]').length`); n > 0 {
		t.Errorf("%d elements were made of a command's text", n)
	}
	p.waitStill()

	// A command that fills more than the page is there whole, and comes before
	// what one can answer.
	long := "touch long-made #" + strings.Repeat(" and one more word", 200) + " THE-LAST"
	say("run: " + long)
	inView := func(what string) string {
		return `(() => { const n = ` + what + `, v = document.querySelector('.scroll').getBoundingClientRect(); if (!n) return false; const r = n.getBoundingClientRect(); return r.height > 0 && r.top >= v.top - 1 && r.bottom <= v.bottom + 1; })()`
	}
	first := `[...document.querySelectorAll('.ask button')].find((n) => n.textContent === 'Yes')`
	page.Until("the beginning of the long question", inView(`document.querySelector('.ask h2')`))
	page.Shot("long-question")
	if chrome.Eval[bool](page, inView(first)) {
		t.Error("one can say yes before the question was gone through")
	}
	if !strings.Contains(chrome.Eval[string](page, `document.querySelector('.ask .full').innerText`), long) {
		t.Error("the question does not show the whole command")
	}
	chrome.Eval[any](page, `(document.querySelector('.scroll').scrollTop = 1e6, null)`)
	page.Until("its choices", inView(first))
	page.Shot("long-question-choices")
	yes()
	page.Sees("Let it run?")
	if _, err := os.Stat(filepath.Join(w.project, "long-made")); err == nil {
		t.Error("the long command ran after the first tap")
	}
	letItRun()
	page.Gone("Let it run?")
	p.waitStill()
	if _, err := os.Stat(filepath.Join(w.project, "long-made")); err != nil {
		t.Error(err)
	}

	// The program of the page is killed and started again. What is sent
	// meanwhile is said once.
	port := strings.TrimSuffix(base[strings.LastIndex(base, ":")+1:], "/")
	for _, p := range w.processes() {
		if pid, line, _ := strings.Cut(p, " "); strings.HasPrefix(line, w.exe+" web ") {
			if n, err := strconv.Atoi(pid); err != nil || syscall.Kill(n, syscall.SIGKILL) != nil {
				t.Fatal(p)
			}
		}
	}
	web.wait("[exit 137]")
	page.Sees("It goes on by itself")
	w.open(160, "web", "--addr", "127.0.0.1:"+port).link()
	page.Gone("It goes on by itself")
	say("after it came back")
	page.Sees("You said: after it came back")
	if n := times("after it came back"); n != 1 {
		t.Errorf("a message after the restart is there %d times", n)
	}

	// A new conversation: only once the person allowed it, and it asks.
	chrome.Eval[any](page, `(location.hash = '#/new', null)`)
	page.Sees("set webUINewConversations to true")
	settings := filepath.Join(w.dir, "home", ".onlybash", "settings.json")
	now, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	w.write(settings, strings.Replace(string(now), "{", `{"webUINewConversations":true,`, 1))
	chrome.Eval[any](page, `(location.hash = '#/', null)`)
	chrome.Eval[any](page, `(setTimeout(() => { location.hash = '#/new'; }, 100), null)`)
	page.Sees("It begins in manual mode")
	page.Shot("new")
	chrome.Eval[any](page, `(document.querySelector('#first').value = 'run: touch begun-by-phone; until [ -e ../go-on ]; do sleep .1; done', document.querySelector('.new form').requestSubmit(), null)`)
	page.Until("the new conversation", `location.hash.startsWith('#/c/')`)
	page.Sees("Do you want to proceed?")
	if _, err := os.Stat(filepath.Join(w.project, "begun-by-phone")); err == nil {
		t.Error("the new conversation did not ask")
	}
	yes()
	letItRun()
	page.Gone("Let it run?")
	// What it changed, while its first turn still runs.
	begun := chrome.Eval[string](page, "location.hash")
	for range 200 {
		if _, err = os.Stat(filepath.Join(w.project, "begun-by-phone")); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatal("the command did not run")
	}
	desk := page.BesideDesk()
	for i, p := range []*chrome.Page{page, desk} {
		p.Go(base + begun + "/changes")
		p.Sees("1 file changed")
		p.Sees("begun-by-phone")
		p.Shot("changes-while-it-runs-" + []string{"phone", "desk"}[i])
	}
	desk.Sees("Working") // in the list beside it
	chrome.Eval[any](page, `(location.hash = '`+begun+`', null)`)
	page.Sees("Working")
	w.write(filepath.Join(w.project, "..", "go-on"), "")
	page.Sees("The command is done.")
	if _, err := os.Stat(filepath.Join(w.project, "begun-by-phone")); err != nil {
		t.Error(err)
	}

	// What needed the terminal before: finding a conversation by what was said,
	// naming it, choosing the effort, what it cost, and going back.
	chrome.Eval[any](page, `(location.hash = '#/', null)`)
	page.Type("input[type=search]", "wednesday's CELEBRATION")
	page.Sees("1 conversation found.")
	page.Shot("search")
	chrome.Eval[any](page, `(document.querySelector('.list a.row').click(), null)`)
	page.Until("the conversation that was found", `document.querySelector('#main a.more')`)
	chrome.Eval[any](page, `(document.querySelector('#main a.more').click(), null)`)
	page.Sees("Cost so far")
	page.Type("#name", " renamed by phone")
	page.Press("Rename")
	page.Sees("Renamed.")
	chrome.Eval[any](page, `(() => { const s = document.querySelector('#effort'); s.value = 'high'; s.form.requestSubmit(); return null; })()`)
	page.Sees("from your next message on")
	page.Shot("about")
	page.Press("Go back to an earlier message")
	page.Press("after it came back")
	page.Sees("What goes back")
	page.Press("Only the conversation")
	page.Until("the choice", `document.activeElement.value === 'conversation'`)
	page.Shot("go-back")
	page.Press("Go back")
	page.Until("the message in the line", `document.querySelector('textarea')?.value === 'after it came back'`)
	page.Sees("onerror=alert(2)") // what was before it
	if n := times("after it came back"); n != 0 {
		t.Errorf("the message is still in the conversation %d times", n)
	}
	page.Sees("renamed by phone")
	// The terminal has it open, and shows it as it is now.
	p.wait("This conversation went back to an earlier message in another place.")
	if strings.Contains(p.screen(), "after it came back") {
		t.Errorf("the terminal still shows what is gone:\n%s", p.screen())
	}
	page.Press("Send")
	page.Sees("You said: after it came back")

	// Signed out from the terminal.
	w.open(100, "web", "devices", "revoke", "all").wait("[exit 0]")
	page.Sees("You are signed out")

	for _, p := range []*chrome.Page{page, other, desk} {
		for _, at := range p.Asked() {
			if !strings.HasPrefix(at, base) {
				t.Errorf("the page asked %s", at)
			}
		}
		for _, bad := range p.Wrong() {
			t.Errorf("in the page: %s", bad)
		}
	}
}
