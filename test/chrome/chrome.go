//go:build linux

// Package chrome drives the Chrome or Chromium that is installed, for tests
// of the browser UI: through the pipe of its DevTools protocol, so that
// nothing has to be downloaded. No program has it in it.
package chrome

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const (
	waitLimit = 20 * time.Second
	// startLimit is for the browser to start, which is not the page's time. The
	// first start on a runner reads the program from a slow disk: 3 to 13 s were
	// measured, and 0.2 s for the next ones.
	startLimit = 90 * time.Second
)

// Browser is one running browser with a profile of its own. Its pages reach
// this computer only.
type Browser struct {
	t   testing.TB
	out *os.File

	mu    sync.Mutex
	next  int
	calls map[int]chan message
	pages map[string]*Page // by the id of their protocol session
	gone  bool
}

type message struct {
	ID      int             `json:"id,omitempty"`
	Session string          `json:"sessionId,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// Start starts the browser, or skips the test where none is installed. With
// ONLYBASH_TEST_REQUIRE_CHROME that fails instead. CHROMIUM names a program.
func Start(t testing.TB) *Browser {
	t.Helper()
	exe := os.Getenv("CHROMIUM")
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser"} {
		if exe == "" {
			exe, _ = exec.LookPath(name)
		}
	}
	if exe == "" {
		if os.Getenv("ONLYBASH_TEST_REQUIRE_CHROME") != "" {
			t.Fatal("Chrome is not installed, and ONLYBASH_TEST_REQUIRE_CHROME is set")
		}
		t.Skip("neither Chrome nor Chromium is installed")
	}
	dir, err := os.MkdirTemp("", "ob-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	theirIn, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	in, theirOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--headless=new", "--remote-debugging-pipe", "--user-data-dir=" + dir, "--no-first-run", "--disable-gpu", "--disable-dev-shm-usage",
		"--disable-background-networking", "--disable-component-update", "--disable-sync", "--disable-extensions",
		// A try to reach an address outside has nothing to go to.
		"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1, EXCLUDE localhost", "about:blank"}
	if os.Getuid() == 0 {
		args = append([]string{"--no-sandbox"}, args...)
	}
	cmd := exec.Command(exe, args...)
	cmd.ExtraFiles = []*os.File{theirIn, theirOut} // 3 and 4
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	log, err := os.Create(filepath.Join(dir, "log"))
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = log
	err = cmd.Start()
	_, _, _ = theirIn.Close(), theirOut.Close(), log.Close()
	if err != nil {
		t.Fatal(err)
	}
	b := &Browser{t: t, out: out, calls: map[int]chan message{}, pages: map[string]*Page{}}
	go b.read(in)
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		_, _ = out.Close(), in.Close()
		for range 20 { // its children write there until they are gone
			if os.RemoveAll(dir) == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	if err := b.callWithin(startLimit, "", "Browser.getVersion", obj{}, nil); err != nil {
		said, _ := os.ReadFile(log.Name())
		t.Fatalf("%s did not start: %v\n%s", exe, err, said[max(0, len(said)-4000):])
	}
	return b
}

func (b *Browser) read(in *os.File) {
	r := bufio.NewReaderSize(in, 1<<20)
	for {
		line, err := r.ReadBytes(0)
		if err != nil {
			b.mu.Lock()
			b.gone = true
			for id, c := range b.calls {
				close(c)
				delete(b.calls, id)
			}
			b.mu.Unlock()
			return
		}
		var m message
		if json.Unmarshal(line[:len(line)-1], &m) != nil {
			continue
		}
		b.mu.Lock()
		if c := b.calls[m.ID]; m.ID != 0 && c != nil {
			delete(b.calls, m.ID)
			c <- m
		}
		p := b.pages[m.Session]
		b.mu.Unlock()
		if p != nil && m.Method != "" {
			p.event(m.Method, m.Params)
		}
	}
}

func (b *Browser) call(session, method string, params, out any) error {
	return b.callWithin(waitLimit, session, method, params, out)
}

func (b *Browser) callWithin(limit time.Duration, session, method string, params, out any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	c := make(chan message, 1)
	b.mu.Lock()
	b.next++
	id := b.next
	line, err := json.Marshal(message{ID: id, Session: session, Method: method, Params: raw})
	if err == nil && !b.gone {
		b.calls[id] = c
		_, err = b.out.Write(append(line, 0))
	} else {
		close(c)
	}
	b.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case m, ok := <-c:
		if !ok {
			return fmt.Errorf("%s: the browser ended", method)
		}
		if m.Error != nil {
			return fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		if out != nil {
			return json.Unmarshal(m.Result, out)
		}
		return nil
	case <-time.After(limit):
		return fmt.Errorf("%s: no answer in %s", method, limit)
	}
}

// Page is a tab.
type Page struct {
	t       testing.TB
	b       *Browser
	context string
	session string

	mu     sync.Mutex
	asked  []string // the addresses that it asked for
	wrong  []string // errors, dialogs, and what its policy refused
	shots  int
	target string
}

type obj = map[string]any

// Phone opens a tab as on a phone, in a new context: with no cookies.
func (b *Browser) Phone() *Page { return b.open("", 390, 844, true) }

// Desk is Phone on a desk.
func (b *Browser) Desk() *Page { return b.open("", 1280, 800, false) }

// Beside opens another tab beside p, with its cookies and storage.
func (p *Page) Beside() *Page { return p.b.open(p.context, 390, 844, true) }

// BesideDesk is Beside on a desk.
func (p *Page) BesideDesk() *Page { return p.b.open(p.context, 1280, 800, false) }

func (b *Browser) open(context string, width, height int, phone bool) *Page {
	b.t.Helper()
	p := &Page{t: b.t, b: b, context: context}
	must := func(session, method string, params, out any) {
		b.t.Helper()
		if err := b.call(session, method, params, out); err != nil {
			b.t.Fatal(err)
		}
	}
	if context == "" {
		var made struct {
			ID string `json:"browserContextId"`
		}
		must("", "Target.createBrowserContext", obj{}, &made)
		p.context = made.ID
	}
	var target struct {
		ID string `json:"targetId"`
	}
	must("", "Target.createTarget", obj{"url": "about:blank", "browserContextId": p.context}, &target)
	p.target = target.ID
	var at struct {
		ID string `json:"sessionId"`
	}
	must("", "Target.attachToTarget", obj{"targetId": target.ID, "flatten": true}, &at)
	p.session = at.ID
	b.mu.Lock()
	b.pages[at.ID] = p
	b.mu.Unlock()
	for _, domain := range []string{"Page", "Runtime", "Network", "Log"} {
		must(p.session, domain+".enable", obj{}, nil)
	}
	must(p.session, "Emulation.setDeviceMetricsOverride", obj{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": phone}, nil)
	must(p.session, "Emulation.setFocusEmulationEnabled", obj{"enabled": true}, nil)
	return p
}

func (p *Page) event(method string, params json.RawMessage) {
	var e struct {
		Request struct {
			URL string `json:"url"`
		} `json:"request"`
		Entry struct {
			Source string `json:"source"`
			Text   string `json:"text"`
		} `json:"entry"`
		Details struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(params, &e)
	p.mu.Lock()
	defer p.mu.Unlock()
	switch method {
	case "Network.requestWillBeSent":
		p.asked = append(p.asked, e.Request.URL)
	case "Runtime.exceptionThrown":
		p.wrong = append(p.wrong, e.Details.Text+" "+e.Details.Exception.Description)
	case "Log.entryAdded":
		if e.Entry.Source == "security" || strings.Contains(e.Entry.Text, "Content Security") {
			p.wrong = append(p.wrong, e.Entry.Text)
		}
	case "Page.javascriptDialogOpening":
		p.wrong = append(p.wrong, "a dialog: "+e.Message)
		go func() { _ = p.b.call(p.session, "Page.handleJavaScriptDialog", obj{"accept": false}, nil) }()
	}
}

// Asked is every address that the page asked for.
func (p *Page) Asked() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.asked...)
}

// Wrong is what went wrong in the page: errors, dialogs, and what its policy
// refused.
func (p *Page) Wrong() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.wrong...)
}

// Go opens an address, and does not wait until it is there.
func (p *Page) Go(address string) {
	p.t.Helper()
	go func() { _ = p.b.call(p.session, "Page.navigate", obj{"url": address}, nil) }()
	if address != "about:blank" {
		p.until("the page "+address, "location.protocol !== 'about:'")
	}
}

// Reload loads the page again.
func (p *Page) Reload() {
	p.t.Helper()
	if err := p.b.call(p.session, "Page.reload", obj{}, nil); err != nil {
		p.t.Fatal(err)
	}
}

// Offline takes the network away from the page, or gives it back.
func (p *Page) Offline(yes bool) {
	p.t.Helper()
	if err := p.b.call(p.session, "Network.emulateNetworkConditions", obj{"offline": yes, "latency": 0, "downloadThroughput": -1, "uploadThroughput": -1}, nil); err != nil {
		p.t.Fatal(err)
	}
}

func (p *Page) eval(code string, out any) error {
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Details *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := p.b.call(p.session, "Runtime.evaluate", obj{"expression": code, "returnByValue": true, "awaitPromise": true}, &r); err != nil {
		return err
	}
	if r.Details != nil {
		return fmt.Errorf("%s: %s", r.Details.Text, r.Details.Exception.Description)
	}
	if out == nil || r.Result.Value == nil {
		return nil
	}
	return json.Unmarshal(r.Result.Value, out)
}

// Eval is the value of an expression in the page.
func Eval[T any](p *Page, code string) (v T) {
	p.t.Helper()
	if err := p.eval(code, &v); err != nil {
		p.t.Fatal(err)
	}
	return v
}

// until waits for an expression to be true. A page that is just being loaded
// has no answer yet.
func (p *Page) until(what, code string) {
	p.t.Helper()
	p.Within(waitLimit, what, code)
}

// Until waits for an expression in the page to be true.
func (p *Page) Until(what, code string) { p.t.Helper(); p.until(what, code) }

// Within is Until with a limit.
func (p *Page) Within(limit time.Duration, what, code string) {
	p.t.Helper()
	var err error
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		var yes bool
		if err = p.eval("Boolean("+code+")", &yes); err == nil && yes {
			return
		}
	}
	var text string
	_ = p.eval("document.body ? document.body.innerText : 'no body'", &text)
	p.shot("failed")
	p.t.Fatalf("never came: %s (%v)\n──── wrong ────\n%s\n──── the page ────\n%s", what, err, strings.Join(p.Wrong(), "\n"), text)
}

func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

// Sees waits until the page shows a text.
func (p *Page) Sees(text string) {
	p.t.Helper()
	p.until(quoted(text), "document.body.innerText.includes("+quoted(text)+")")
}

// Gone waits until the page no longer shows a text.
func (p *Page) Gone(text string) {
	p.t.Helper()
	p.until("the end of "+quoted(text), "!document.body.innerText.includes("+quoted(text)+")")
}

// find is an expression: the first visible button or link that starts so.
func find(name string) string {
	return "[...document.querySelectorAll('button, a, label, summary')].find((n) => n.innerText.trim().startsWith(" + quoted(name) + ") && !n.disabled && n.checkVisibility())"
}

// Press presses the button or link whose words start with name, where it is on
// the screen: what lies over it gets the press instead. A page that still
// loads can move the button away from under the press, and then it is pressed
// again, where it is now.
func (p *Page) Press(name string) {
	p.t.Helper()
	var at []float64
	for range 5 {
		p.until("the button "+quoted(name), find(name))
		at = Eval[[]float64](p, "(() => { const n = "+find(name)+"; n.scrollIntoView({ block: 'center' }); const r = n.getBoundingClientRect(); "+
			"window.pressed = { n, x: r.x, y: r.y, hit: false }; addEventListener('click', (e) => { if (n.contains(e.target)) window.pressed.hit = true; }, { capture: true, once: true }); "+
			"return [r.x + r.width / 2, r.y + r.height / 2]; })()")
		for _, kind := range []string{"mousePressed", "mouseReleased"} {
			if err := p.b.call(p.session, "Input.dispatchMouseEvent", obj{"type": kind, "x": at[0], "y": at[1], "button": "left", "clickCount": 1}, nil); err != nil {
				p.t.Fatal(err)
			}
		}
		var moved bool
		if p.eval("(() => { const p = window.pressed; if (!p || p.hit) return false; const r = p.n.getBoundingClientRect(); return p.n.isConnected && (r.x !== p.x || r.y !== p.y); })()", &moved) != nil || !moved {
			return
		}
	}
	p.t.Fatalf("the button %q moved away from every press", name)
}

// Type writes text into the field that a selector names.
func (p *Page) Type(selector, text string) {
	p.t.Helper()
	p.until("the field "+selector, "document.querySelector("+quoted(selector)+")")
	Eval[any](p, "(document.querySelector("+quoted(selector)+").focus(), null)")
	if err := p.b.call(p.session, "Input.insertText", obj{"text": text}, nil); err != nil {
		p.t.Fatal(err)
	}
}

// Key presses a key that writes nothing, by its name in a KeyboardEvent.
func (p *Page) Key(name string) {
	p.t.Helper()
	code := map[string]int{"Tab": 9, "Enter": 13, "Escape": 27, "ArrowUp": 38, "ArrowDown": 40}[name]
	if code == 0 {
		p.t.Fatalf("the key %s is not known here", name)
	}
	press := obj{"type": "keyDown", "key": name, "code": name, "windowsVirtualKeyCode": code}
	if name == "Enter" { // it follows a link only as a character
		press["text"] = "\r"
	}
	for range 2 {
		if err := p.b.call(p.session, "Input.dispatchKeyEvent", press, nil); err != nil {
			p.t.Fatal(err)
		}
		delete(press, "text")
		press["type"] = "keyUp"
	}
}

// Shot keeps a picture in the folder ONLYBASH_TEST_SHOTS, if that is set.
func (p *Page) Shot(name string) { p.t.Helper(); p.shot(name) }

func (p *Page) shot(name string) {
	dir := os.Getenv("ONLYBASH_TEST_SHOTS")
	if dir == "" {
		return
	}
	var r struct {
		Data string `json:"data"`
	}
	if err := p.b.call(p.session, "Page.captureScreenshot", obj{"format": "png"}, &r); err != nil {
		return
	}
	data, _ := base64.StdEncoding.DecodeString(r.Data)
	p.shots++
	_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%02d-%s.png", strings.ReplaceAll(p.t.Name(), "/", "-"), p.shots, name)), data, 0o600)
}
