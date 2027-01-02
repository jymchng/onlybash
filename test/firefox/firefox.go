//go:build linux

// Package firefox drives the Firefox that is installed, for tests of the
// browser UI: through its own geckodriver, so that nothing has to be
// downloaded. No program has it in it.
package firefox

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const waitLimit = 20 * time.Second

// Page is the one tab of a running Firefox with a profile of its own.
type Page struct {
	t     testing.TB
	at    string // the driver's address of the session
	shots int
}

type obj = map[string]any

// Start starts Firefox without a window, or skips the test where it or
// geckodriver is not installed. With ONLYBASH_TEST_REQUIRE_FIREFOX that fails
// instead. GECKOWEBDRIVER names the driver's folder, as on GitHub's runners.
func Start(t testing.TB) *Page {
	t.Helper()
	required := os.Getenv("ONLYBASH_TEST_REQUIRE_FIREFOX") != ""
	if !required && os.Getenv("CI") != "" {
		t.Skip("in CI the job of the end-to-end tests runs it")
	}
	driver, err := exec.LookPath("geckodriver")
	if dir := os.Getenv("GECKOWEBDRIVER"); err != nil && dir != "" {
		driver, err = exec.LookPath(filepath.Join(dir, "geckodriver"))
	}
	if err == nil {
		_, err = exec.LookPath("firefox")
	}
	if err != nil {
		if required {
			t.Fatalf("ONLYBASH_TEST_REQUIRE_FIREFOX is set, and Firefox cannot be started: %v", err)
		}
		t.Skipf("Firefox and geckodriver are not both installed: %v", err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	_ = l.Close()
	_, port, _ := net.SplitHostPort(address)
	dir := t.TempDir()
	var log bytes.Buffer
	cmd := exec.Command(driver, "--allow-system-access", "--host", "127.0.0.1", "--port", port)
	cmd.Env = append(os.Environ(), "HOME="+dir, "TMPDIR="+dir, "MOZ_HEADLESS=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = &log, &log
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := &Page{t: t, at: "http://" + address}
	t.Cleanup(func() {
		if p.at != "http://"+address {
			_ = p.call("DELETE", "", nil, nil)
		}
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("geckodriver:\n%s", log.String())
		}
	})
	for end := time.Now().Add(waitLimit); ; time.Sleep(50 * time.Millisecond) {
		if err = p.call("GET", "/status", nil, nil); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("geckodriver does not answer: %v", err)
		}
	}
	var made struct {
		ID string `json:"sessionId"`
	}
	prefs := obj{ // it asks nobody outside
		"network.proxy.type": 1, "network.proxy.http": "127.0.0.1", "network.proxy.http_port": 9, "network.proxy.ssl": "127.0.0.1", "network.proxy.ssl_port": 9,
		"network.proxy.no_proxies_on": "127.0.0.1", "app.update.enabled": false, "datareporting.policy.dataSubmissionEnabled": false,
	}
	if err := p.call("POST", "/session", obj{"capabilities": obj{"alwaysMatch": obj{"browserName": "firefox", "moz:firefoxOptions": obj{"args": []string{"-headless"}, "prefs": prefs}}}}, &made); err != nil {
		t.Fatal(err)
	}
	p.at += "/session/" + made.ID
	return p
}

// call sends one command of the WebDriver protocol.
func (p *Page) call(method, path string, body, out any) error {
	var rd io.Reader
	if method == "POST" {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, p.at+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c := http.Client{Timeout: time.Minute, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s %s: %s", method, path, raw)
	}
	var in struct {
		Value json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &in); err != nil || out == nil {
		return err
	}
	return json.Unmarshal(in.Value, out)
}

func (p *Page) must(method, path string, body, out any) {
	p.t.Helper()
	if err := p.call(method, path, body, out); err != nil {
		p.t.Fatal(err)
	}
}

// Size gives the page a size. A window cannot be as narrow as a phone, so it is
// the part of it with the page that gets narrow.
func (p *Page) Size(width, height int) {
	p.t.Helper()
	p.must("POST", "/window/rect", obj{"width": width + 300, "height": height + 300}, nil)
	p.must("POST", "/moz/context", obj{"context": "chrome"}, nil)
	style := fmt.Sprintf("min-width:%[1]dpx;max-width:%[1]dpx;min-height:%[2]dpx;max-height:%[2]dpx", width, height)
	p.must("POST", "/execute/sync", obj{"script": "gBrowser.selectedBrowser.style.cssText = arguments[0]", "args": []any{style}}, nil)
	p.must("POST", "/moz/context", obj{"context": "content"}, nil)
	p.Until("the size", fmt.Sprintf("innerWidth === %d && innerHeight === %d", width, height))
}

// Go opens an address.
func (p *Page) Go(address string) { p.t.Helper(); p.must("POST", "/url", obj{"url": address}, nil) }

// Eval is the value of an expression in the page.
func Eval[T any](p *Page, code string) (v T) {
	p.t.Helper()
	p.must("POST", "/execute/sync", obj{"script": "return (" + code + ")", "args": []any{}}, &v)
	return v
}

// Until waits for an expression in the page to be true.
func (p *Page) Until(what, code string) {
	p.t.Helper()
	var err error
	for end := time.Now().Add(waitLimit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		var yes bool
		if err = p.call("POST", "/execute/sync", obj{"script": "return Boolean(" + code + ")", "args": []any{}}, &yes); err == nil && yes {
			return
		}
	}
	var text string
	_ = p.call("POST", "/execute/sync", obj{"script": "return document.body.innerText", "args": []any{}}, &text)
	p.Shot("failed")
	p.t.Fatalf("never came: %s (%v)\n──── the page ────\n%s", what, err, text)
}

func quoted(s string) string { b, _ := json.Marshal(s); return string(b) }

// Sees waits until the page shows a text.
func (p *Page) Sees(text string) {
	p.t.Helper()
	p.Until(quoted(text), "document.body.innerText.includes("+quoted(text)+")")
}

// element is the driver's name of the element that a script finds.
func (p *Page) element(what, code string) string {
	p.t.Helper()
	p.Until(what, code)
	for _, id := range Eval[map[string]string](p, code) {
		return id
	}
	p.t.Fatalf("%s is no element", what)
	return ""
}

// Press presses the visible button or link whose words start with name, as a
// person does: the driver refuses when something else lies over it.
func (p *Page) Press(name string) {
	p.t.Helper()
	id := p.element("the button "+quoted(name), "[...document.querySelectorAll('button, a, label, summary')].find((n) => n.innerText.trim().startsWith("+quoted(name)+") && !n.disabled && n.checkVisibility())")
	p.must("POST", "/element/"+id+"/click", obj{}, nil)
}

// Enter is the key, for Type.
const Enter = "\uE007"

// Type writes text into the field that a selector names.
func (p *Page) Type(selector, text string) {
	p.t.Helper()
	id := p.element("the field "+selector, "document.querySelector("+quoted(selector)+")")
	p.must("POST", "/element/"+id+"/value", obj{"text": text}, nil)
}

// Shot keeps a picture in the folder ONLYBASH_TEST_SHOTS, if that is set.
func (p *Page) Shot(name string) {
	dir := os.Getenv("ONLYBASH_TEST_SHOTS")
	var data string
	if dir == "" || p.call("GET", "/screenshot", nil, &data) != nil {
		return
	}
	raw, _ := base64.StdEncoding.DecodeString(data)
	p.shots++
	_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%02d-%s.png", strings.ReplaceAll(p.t.Name(), "/", "-"), p.shots, name)), raw, 0o600)
}
