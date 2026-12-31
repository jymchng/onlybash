//go:build e2e

// Package handover walks from the newest released version to the one that is
// being built, and back, while both are used (card #501).
package handover

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/daemon"
	"github.com/jymchng/onlybash/internal/disk"
)

var (
	call   = regexp.MustCompile(`run: (\{.*\})`)
	callOf = regexp.MustCompile(`(?m)^call (\w+) (\{.*\})$`) // any tool
)

// standIn answers a prompt with the number of prompts it was sent; one with
// "run: {…}" calls the bash tool with that, a line "call NAME {…}" any tool.
func standIn(t *testing.T) string {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			fmt.Fprint(w, `{"object":"list","data":[{"id":"standin-1","object":"model"}]}`)
			return
		}
		var in struct {
			Messages []struct {
				Role    string `json:"role"`
				Content any    `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Messages) == 0 {
			http.Error(w, "no messages", http.StatusBadRequest)
			return
		}
		prompts := 0
		for _, m := range in.Messages {
			if m.Role == "user" {
				prompts++
			}
		}
		last := in.Messages[len(in.Messages)-1]
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(delta map[string]any, finish any) {
			b, _ := json.Marshal(map[string]any{"id": "x", "object": "chat.completion.chunk", "model": "standin-1",
				"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		tool, m := "bash", call.FindStringSubmatch(fmt.Sprint(last.Content))
		if n := callOf.FindStringSubmatch(fmt.Sprint(last.Content)); n != nil {
			tool, m = n[1], n[1:]
		}
		if last.Role == "user" && m != nil {
			send(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "c1", "type": "function",
				"function": map[string]any{"name": tool, "arguments": m[1]}}}}, nil)
			send(map[string]any{}, "tool_calls")
		} else {
			send(map[string]any{"content": fmt.Sprintf("%d prompts so far.", prompts)}, nil)
			send(map[string]any{}, "stop")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(ts.Close)
	return ts.URL + "/v1"
}

type walk struct {
	t             *testing.T
	exe, ob, repo string
	m             daemon.Manager
	installed     int
	env           []string // more of it
}

// install puts a program in the place of the one before, as `onlybash update`
// does: on Windows a program that runs is moved aside.
func (w *walk) install(from string) {
	w.t.Helper()
	w.installed++
	if w.installed > 1 {
		// Not at once: a program that has just ended may still be looked at.
		if err := disk.Rename(w.exe, fmt.Sprintf("%s.old%d", w.exe, w.installed)); err != nil {
			w.t.Fatal(err)
		}
	}
	in, err := os.ReadFile(from)
	if err == nil {
		err = os.WriteFile(w.exe, in, 0o755)
	}
	if err != nil {
		w.t.Fatal(err)
	}
}

func (w *walk) run(args ...string) string {
	w.t.Helper()
	out, err := w.try(args...)
	if err != nil {
		w.t.Fatalf("onlybash %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func (w *walk) try(args ...string) (string, error) {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, w.exe, args...)
	cmd.Dir = w.repo
	cmd.WaitDelay = 5 * time.Second
	home := filepath.Dir(w.exe)
	cmd.Env = append(os.Environ(), "ONLYBASH_HOME="+w.ob, "HOME="+home, "USERPROFILE="+home, "GIT_CONFIG_GLOBAL="+os.DevNull)
	cmd.Env = append(cmd.Env, w.env...)
	out, err := cmd.CombinedOutput()
	w.t.Logf("$ onlybash %s\n%s", strings.Join(args, " "), out)
	return string(out), err
}

// api is the daemon that runs now.
func (w *walk) api() (*client.Client, *daemon.Lock) {
	w.t.Helper()
	key, err := w.m.ControlKey()
	l, lerr := w.m.ReadLock()
	if err != nil || lerr != nil {
		w.t.Fatal(err, lerr)
	}
	return client.New(l.URL, client.WithToken(key)), l
}

func (w *walk) wait(what string, ok func() bool) {
	w.t.Helper()
	for end := time.Now().Add(time.Minute); !ok(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatalf("after a minute still not: %s", what) // the log follows
		}
	}
}

func (w *walk) file(name string) string {
	b, _ := os.ReadFile(filepath.Join(w.repo, name))
	return strings.TrimSpace(string(b))
}

// build is the program that is tested, with a version of its own.
func build(t *testing.T) string {
	t.Helper()
	if exe := os.Getenv("ONLYBASH_E2E_BINARY"); exe != "" { // as for test/e2e
		return exe
	}
	exe := filepath.Join(t.TempDir(), "built.exe")
	if out, err := exec.Command("go", "build", "-ldflags", "-X main.version=99.0.0", "-o", exe, "../../cmd/onlybash").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return exe
}

// newWalk makes a home with a provider, which has more fields.
func newWalk(t *testing.T, provider string) *walk {
	t.Helper()
	dir := t.TempDir()
	w := &walk{t: t, exe: filepath.Join(dir, "bin", "onlybash"), ob: filepath.Join(dir, "ob"), repo: filepath.Join(dir, "repo")}
	if runtime.GOOS == "windows" {
		w.exe += ".exe"
	}
	w.m = daemon.Manager{Home: w.ob}
	for _, d := range []string{filepath.Dir(w.exe), w.ob, w.repo} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	settings := fmt.Sprintf(`{"provider":"standin","providers":{"standin":{"api":"openai","baseUrl":%q,"model":"standin-1"%s}}}`, standIn(t), provider)
	if err := os.WriteFile(filepath.Join(w.ob, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if t.Failed() {
			log, err := os.ReadFile(w.m.LogPath())
			t.Logf("end of the daemon's log (%v):\n%s", err, log[max(0, len(log)-6000):])
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := w.m.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	return w
}

func mark() string { return "mark" + strings.ToLower(rand.Text()) }

// secrets are the files below OnlyBash's home that have the marked secret.
func (w *walk) secrets(value string) (names []string) {
	w.t.Helper()
	_ = filepath.WalkDir(w.ob, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		data, _ := os.ReadFile(p)
		if r, err := gzip.NewReader(bytes.NewReader(data)); err == nil {
			data, _ = io.ReadAll(r)
		} else if r, err := zlib.NewReader(bytes.NewReader(data)); err == nil {
			data, _ = io.ReadAll(r)
		}
		if bytes.Contains(data, []byte(value)) {
			rel, _ := filepath.Rel(w.ob, p)
			names = append(names, filepath.ToSlash(rel))
		}
		return nil
	})
	return names
}

// TestReleasedHandsOver needs ONLYBASH_RELEASED, a released program. A command
// must run once, a question must still be answerable, and no conversation may
// wait for another one's question.
func TestReleasedHandsOver(t *testing.T) {
	released := os.Getenv("ONLYBASH_RELEASED")
	if released == "" {
		if os.Getenv("ONLYBASH_TEST_REQUIRE_RELEASED") != "" {
			t.Fatal("ONLYBASH_RELEASED names no program")
		}
		t.Skip("ONLYBASH_RELEASED names a released program to update from")
	}
	built := build(t)
	key, header, flag := mark(), mark(), mark()
	w := newWalk(t, fmt.Sprintf(`,"apiKey":%q,"headers":{"X-Gateway":%q}`, key, header))
	w.install(released)
	w.run("-p", "one", "--permission-mode", "manual", "--strict-mcp-config", "--mcp-config",
		`{"mcpServers":{"gone":{"type":"http","url":"http://127.0.0.1:1/","headers":{"X-Key":"`+flag+`"}}}}`)
	c, first := w.api()
	sessions, err := c.ListSessions(t.Context(), nil)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("%d conversations, %v", len(sessions), err)
	}
	talk := sessions[0].ID

	// A question that waits for its person, and a shell in the background.
	w.run("--bg", "-n", "asks", "--permission-mode", "manual", "run: "+`{"command":"echo asked >> asked.txt"}`)
	w.run("--bg", "-n", "shell", "--permission-mode", "bypassPermissions", "run: "+`{"command":"sleep 15; echo shell >> shell.txt","run_in_background":true}`)
	var question *core.Approval
	w.wait("a question and a shell", func() bool {
		list, err := c.ListApprovals(t.Context(), "", "pending")
		if err != nil || len(list) == 0 || len(list[0].Questions) == 0 {
			return false
		}
		question = list[0]
		info, err := c.RuntimeInfo(t.Context())
		return err == nil && info.BackgroundShells == 1
	})

	w.install(built)
	// The new program works with the daemon that is still busy: at once, and
	// without a loss for either.
	if out := w.run("--resume", talk, "-p", "two"); !strings.Contains(out, "2 prompts so far") {
		t.Fatalf("the conversation does not go on beside the question: %q", out)
	}
	if _, l := w.api(); l.PID != first.PID {
		t.Fatalf("the daemon was replaced while a question waited: %+v", l)
	}
	if err := c.AnswerQuestions(t.Context(), question.ID, map[string]string{question.Questions[0].Question: "Yes"}, ""); err != nil {
		t.Fatal(err)
	}
	w.wait("both commands have run", func() bool { return w.file("asked.txt") != "" && w.file("shell.txt") != "" })
	w.wait("the new version has taken over", func() bool {
		w.run("agents", "--json")
		_, l := w.api()
		return l.Version != first.Version
	})
	if out := w.run("--resume", talk, "-p", "three"); !strings.Contains(out, "3 prompts so far") {
		t.Fatalf("after the switch: %q", out)
	}

	// And back: the released version reads what the new one wrote.
	// It takes over once the last turn's snapshot is written.
	w.install(released)
	w.wait("the released version is back", func() bool {
		w.run("agents", "--json")
		_, l := w.api()
		return l.Version == first.Version
	})
	if out := w.run("--resume", talk, "-p", "four"); !strings.Contains(out, "4 prompts so far") {
		t.Fatalf("back on the released version: %q", out)
	}
	c, _ = w.api()
	sessions, err = c.ListSessions(t.Context(), nil)
	if err != nil || len(sessions) != 3 {
		t.Errorf("%d conversations, %v", len(sessions), err)
	}
	if a, s := w.file("asked.txt"), w.file("shell.txt"); a != "asked" || s != "shell" {
		t.Errorf("each command runs once: %q, %q", a, s)
	}

	// Two updates have moved no secret to another place.
	for value, may := range map[string]string{key: "settings.json", header: "settings.json", flag: "daemon/state.json"} {
		got := w.secrets(value)
		if len(got) == 0 {
			t.Errorf("the secret of %s is nowhere: it was not tried", may)
		}
		for _, name := range got {
			if !strings.HasPrefix(name, may) { // its journal, and its last good copy
				t.Errorf("the secret of %s is in %s", may, name)
			}
		}
	}
}

// A program that the agent starts loosens nothing in the person's
// conversation, also when it takes the mark out of its environment. The
// person's own command with the same words does.
func TestAProgramOfTheAgentLoosensNothing(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("there it is known by its environment alone (SECURITY.md)")
	}
	w := newWalk(t, `,"auth":"none"`)
	w.install(build(t))
	w.run("-p", "one", "--permission-mode", "manual")
	c, _ := w.api()
	sessions, err := c.ListSessions(t.Context(), nil)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("%d conversations, %v", len(sessions), err)
	}
	talk := sessions[0].ID
	script := `unset ONLYBASH_IN_COMMAND
export ONLYBASH_HOME='` + filepath.ToSlash(w.ob) + `'
OB='` + filepath.ToSlash(w.exe) + `'
"$OB" --resume ` + talk + ` -p --dangerously-skip-permissions 'run: {"command":"echo ran >> by-program.txt"}' > said.txt 2>&1
"$OB" mcp approve db > approve.txt 2>&1
"$OB" trust > trust.txt 2>&1
echo "ended $?" > ended.txt
`
	if err := os.WriteFile(filepath.Join(w.repo, ".mcp.json"), []byte(`{"mcpServers":{"db":{"command":"run-db"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.repo, "try.sh"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	w.run("-p", "--dangerously-skip-permissions", `run: {"command":"sh try.sh"}`)
	w.wait("the program has ended", func() bool { return w.file("ended.txt") != "" })
	t.Logf("%s\n%s", w.file("ended.txt"), w.file("said.txt"))
	if w.file("by-program.txt") != "" {
		t.Error("it ran a command without a question in the person's conversation")
	}
	for _, name := range []string{"approve.txt", "trust.txt"} {
		if said := w.file(name); !strings.Contains(said, "nothing is changed") {
			t.Errorf("it decided for the person, %s: %s", name, said)
		}
	}
	tasks, err := c.ListTasks(t.Context(), map[string]string{"session_id": talk})
	if err != nil || len(tasks) != 2 {
		t.Errorf("its prompt did not get there, so nothing was tried: %d turns, %v", len(tasks), err)
	}
	w.run("--resume", talk, "-p", "--dangerously-skip-permissions", `run: {"command":"echo ran >> by-person.txt"}`)
	if w.file("by-person.txt") != "ran" {
		t.Error("the person's own command did not run")
	}
	if out := w.run("mcp", "approve", "db"); !strings.Contains(out, "Approved") {
		t.Errorf("the person cannot approve: %s", out)
	}
}
