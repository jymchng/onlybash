//go:build e2e && linux

package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// A turn on another computer can end without reading the message that waits for
// it. Another turn answers it then, and msg --wait says what that one says.
func TestMsgWaitsForTheTurnThatReadsIt(t *testing.T) {
	t.Parallel()
	const gated = "read line < {gate}" // starts no process, which a busy computer may refuse
	manual, free := []string{"--bg", "--permission-mode", "manual"}, []string{"--bg", "--dangerously-skip-permissions"}
	schema := []string{"-p", "--dangerously-skip-permissions", "--json-schema", `{"type":"object","properties":{"color":{"type":"string"}},"required":["color"]}`}
	for name, c := range map[string]struct {
		flags []string // of the turn at work
		say   string   // what it is told; {gate} is the pipe it reads from
		no    bool     // it asks, and the answer is no
		first string   // what it ends with
		old   bool     // the host does not say which turn read a message
	}{
		"a no to a question":                   {flags: manual, say: "run: touch made", no: true, first: "declined"},
		"a tool that ends it":                  {flags: schema, say: "last: " + gated, first: "red"},
		"one that does read it":                {flags: free, say: "run: " + gated},
		"an older host, a no":                  {flags: manual, say: "run: touch made", no: true, first: "declined", old: true},
		"an older host, one that does read it": {flags: free, say: "run: " + gated, old: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWalk(t)
			w.closedOff()
			host, gate := w.host(), filepath.Join(w.dir, "gate")
			front, arrived := inFront(t, host, c.old)
			if err := syscall.Mkfifo(gate, 0o600); err != nil {
				t.Fatal(err)
			}
			pipe, err := os.OpenFile(gate, os.O_RDWR, 0) // for both, so that opening it waits for nobody
			if err != nil {
				t.Fatal(err)
			}
			defer pipe.Close()
			w.command("remote", "add", "lab", "--url", front.URL, "--token-env", "LAB_TOKEN")
			w.command("remote", "list") // the daemon here is up
			var wait sync.WaitGroup
			wait.Go(func() {
				args := append([]string{"--server", host, "--token", "token-of-the-host", "-n", "there"}, c.flags...)
				if out, code := w.started("", append(args, strings.ReplaceAll(c.say, "{gate}", gate))...); code != 0 {
					t.Errorf("the turn at work: exit code %d\n%s", code, out)
				}
			})
			var tasks struct {
				Tasks []struct {
					State, Result string
				}
			}
			ask(t, "the turn is at work", func() bool {
				w.onHost("GET", host+"/v1/tasks", "", &tasks)
				return len(tasks.Tasks) == 1 && (tasks.Tasks[0].State == "RUNNING" || c.no && tasks.Tasks[0].State != "QUEUED")
			})
			var asked struct {
				Approvals []struct {
					ID string `json:"approval_id"`
				}
			}
			if c.no {
				ask(t, "it asks", func() bool { w.onHost("GET", host+"/v1/approvals", "", &asked); return len(asked.Approvals) == 1 })
			}
			var out string
			var code int
			wait.Go(func() {
				out, code = w.started("", "msg", "--wait", "--timeout", "20s", "lab:there", "which", "branch?")
			})
			select {
			case <-arrived:
			case <-time.After(waitLimit):
				t.Error("the message never came to the turn at work")
			}
			if c.no {
				w.onHost("POST", host+"/v1/approvals/"+asked.Approvals[0].ID+"/decision", `{"decision":"denied"}`, nil)
			} else {
				_, _ = pipe.WriteString("go\n")
			}
			wait.Wait()
			w.onHost("GET", host+"/v1/tasks", "", &tasks)
			t.Logf("msg --wait: exit code %d\n%s\nturns on the host: %+v", code, out, tasks.Tasks)
			if want := map[bool]int{true: 1, false: 2}[c.first == ""]; len(tasks.Tasks) != want {
				said, _ := w.started("", "logs", "lab:there")
				t.Fatalf("%d turns on the host, want %d\n%s", len(tasks.Tasks), want, said)
			}
			if c.first != "" && (tasks.Tasks[0].State != "COMPLETED" || !strings.Contains(tasks.Tasks[0].Result, c.first)) {
				t.Errorf("the turn at work ended otherwise: %+v", tasks.Tasks[0])
			}
			if c.old && c.first != "" {
				if code == 0 || strings.Contains(out, c.first) || !strings.Contains(out, "ended without reading the message") {
					t.Errorf("an older host: exit code %d\n%s", code, out)
				}
				return
			}
			if code != 0 || !strings.Contains(out, "You said:") || !strings.Contains(out, "which branch?") {
				t.Errorf("no answer to the message: exit code %d\n%s", code, out)
			}
		})
	}
}

// inFront passes everything on to the host and tells when a running turn there
// has been given a message. An old one is as the hosts before messages.turn.
func inFront(t *testing.T, host string, old bool) (*httptest.Server, <-chan struct{}) {
	to, err := url.Parse(host)
	if err != nil {
		t.Fatal(err)
	}
	arrived := make(chan struct{}, 9)
	proxy := httputil.NewSingleHostReverseProxy(to)
	proxy.ModifyResponse = func(r *http.Response) error {
		switch path := r.Request.URL.Path; {
		case r.Request.Method == http.MethodPost && strings.HasSuffix(path, "/messages") && r.StatusCode == http.StatusAccepted:
			arrived <- struct{}{}
		case old && path == "/v1/runtime/info":
			data, err := io.ReadAll(r.Body)
			if err != nil {
				return err
			}
			data = bytes.ReplaceAll(data, []byte(`"messages.turn",`), nil)
			r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(data)), int64(len(data))
			r.Header.Set("Content-Length", strconv.Itoa(len(data)))
		}
		return nil
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if old && r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/messages/") {
			http.NotFound(rw, r)
			return
		}
		r.Header.Del("Accept-Encoding")
		proxy.ServeHTTP(rw, r)
	}))
	t.Cleanup(func() { srv.CloseClientConnections(); srv.Close() })
	return srv, arrived
}

func ask(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(waitLimit); !is(); time.Sleep(pollEvery) {
		if time.Now().After(end) {
			t.Fatalf("never: %s", what)
		}
	}
}

// onHost asks the walk's other server.
func (w *walk) onHost(method, url, body string, out any) {
	w.t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token-of-the-host")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || out != nil && json.Unmarshal(data, out) != nil {
		w.t.Fatalf("%s %s: %d %s", method, url, res.StatusCode, data)
	}
}
