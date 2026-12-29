//go:build linux || windows

package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The daemon knows a program below it also when the program took the mark out
// of its environment and the process that started it is gone. The test runs
// itself: as the daemon, as a program of it, and as that one's own.
func TestDaemonKnowsWhatItStarted(t *testing.T) {
	again := func(part, url string) *exec.Cmd {
		c := exec.Command(os.Args[0], "-test.run=^TestDaemonKnowsWhatItStarted$")
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "OB_TEST_") && !strings.HasPrefix(kv, "ONLYBASH_") {
				c.Env = append(c.Env, kv)
			}
		}
		c.Env = append(c.Env, "OB_TEST_PART="+part, "OB_TEST_URL="+url)
		return c
	}
	ask := func(url string) string {
		resp, err := http.Get(url)
		if err != nil {
			return err.Error()
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	url := os.Getenv("OB_TEST_URL")
	switch os.Getenv("OB_TEST_PART") {
	case "daemon":
		MarkDescendants()
		asked := make(chan string, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			why := notAPerson(r)
			_, _ = io.WriteString(w, why)
			if r.URL.Path == "/left" {
				asked <- why
			}
		}))
		defer srv.Close()
		if err := again("starts", srv.URL).Run(); err != nil {
			t.Fatal(err)
		}
		select {
		case why := <-asked:
			_, _ = os.Stdout.WriteString("LEFT[" + why + "]\nURL[" + srv.URL + "]\n")
		case <-time.After(20 * time.Second):
			t.Fatal("nobody asked")
		}
		_, _ = io.Copy(io.Discard, os.Stdin) // until the test has asked
		return
	case "starts":
		if err := again("left", url).Start(); err != nil {
			t.Fatal(err)
		}
		return
	case "left":
		time.Sleep(500 * time.Millisecond) // its parent ends
		ask(url + "/left")
		return
	}
	d := again("daemon", "")
	in, err := d.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := d.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(); _ = d.Wait() }()
	var said strings.Builder
	buf := make([]byte, 4096)
	for !strings.Contains(said.String(), "URL[") {
		n, err := out.Read(buf)
		said.Write(buf[:n])
		if err != nil {
			t.Fatalf("%v: %s", err, said.String())
		}
	}
	if !strings.Contains(said.String(), "LEFT["+fromCommand+"]") {
		t.Errorf("a program that cut itself loose: %s", said.String())
	}
	_, rest, _ := strings.Cut(said.String(), "URL[")
	at, _, _ := strings.Cut(rest, "]")
	if why := ask(at); why != "" {
		t.Errorf("a program that the daemon did not start: %q", why)
	}
}

// The program at the other end of a connection is looked for once, unless it
// was not found.
func TestConnectionIsLookedAtOnce(t *testing.T) {
	c, looks, answer := &connOrigin{}, 0, fromUnknown
	look := func() string { looks++; return answer }
	if c.get(look) != fromUnknown || c.get(look) != fromUnknown || looks != 2 {
		t.Fatalf("looked %d times for one not found", looks)
	}
	answer = fromCommand
	c.get(look)
	answer = ""
	if got := c.get(look); got != fromCommand || looks != 3 {
		t.Fatalf("%q after %d looks", got, looks)
	}
}
