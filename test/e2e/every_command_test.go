//go:build e2e && linux

package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Every command of the program is started for real (card #522): `onlybash
// attach` crashed at its start in three releases, as no test started it. The
// list of commands is the program's own, so a new one is in here by itself:
// with --help and without arguments at once, and the test fails until uses
// has one sensible use of it, or leftOut the reason why there is none.

// use is one sensible use of a command.
type use struct {
	line string            // the words after onlybash; {x} is what an earlier use saved
	in   string            // standard input
	code int               // the exit code
	says string            // part of the output
	save map[string]string // name: a regular expression, whose first group is kept
	keys string            // in a terminal: "text>key", the key to press once the text shows
}

// uses goes through the commands in one home, in this order.
var uses = []use{
	{line: "help", says: "Usage:"},
	{line: "version --json", says: `"api_version"`},
	{line: "completion bash", says: "complete -o default"}, {line: "completion zsh", says: "compdef"},
	{line: "completion fish", says: "complete -c"}, {line: "completion powershell", says: "Register-"},
	{line: "changelog --all --brief", says: "0.8.210"}, {line: "release-notes 0.8.210", says: "0.8.210"},

	{line: "config path", says: "settings.json"}, {line: "config providers", says: "standin"},
	{line: "config init --print", says: "provider"}, {line: "config env", says: "ONLYBASH_HOME"},
	{line: "config set theme dark", says: "set theme"}, {line: "config get theme", says: "dark"}, {line: "config unset theme", says: "unset theme"},
	{line: "config add-provider second --api openai --base-url http://127.0.0.1:1/v1 --auth none", says: "added provider second"},
	{line: "config check", says: "standin"},
	{line: "auth login openai", in: "sk-of-the-test\n", says: "Stored key"}, {line: "auth status", says: `"openai"`}, {line: "auth logout openai", says: "logged out"},

	{line: "agent create --name tester --json", save: map[string]string{"agent": `"id": "([^"]+)"`}},
	{line: "agent list", says: "tester"}, {line: "agent get {agent}", says: "tester"},
	{line: "session create --agent {agent} --json", save: map[string]string{"empty": `"session_id": "([^"]+)"`}},
	{line: "session list", says: "{empty}"}, {line: "session get {empty}", says: "{agent}"}, {line: "session close {empty}", says: "closed"},
	{line: "task submit --agent {agent} --json hello", save: map[string]string{"task": `"task_id": "([^"]+)"`}},
	{line: "task watch {task}", says: "You said: hello"}, {line: "task get {task}", says: "COMPLETED"}, {line: "task list", says: "{task}"},
	{line: "task result {task}", says: "You said: hello"}, {line: "task cancel {task}", code: 1, says: "invalid_transition"},
	{line: "agent delete {agent}"},
	{line: "run --json hello", says: `"You said: hello"`},
	{line: "chat -p hello", says: "You said: hello"},

	{line: "--bg -n review --json hello", save: map[string]string{"session": `"session_id": "([^"]+)"`}},
	{line: "msg --wait review again", says: "You said:"}, {line: "sockets", says: "review"}, {line: "logs review", says: "You said: hello"},
	{line: "session transcript {session}", says: "You said: hello"}, {line: "session export review", says: "You said: hello"},
	{line: "agents --json", says: "{session}"},
	{line: "respawn {session}", says: "Restarted"}, {line: "stop {session}", says: "Stopped"}, {line: "kill {session}", says: "Stopped"},
	{line: "--continue -p more", says: "You said: more"}, {line: "--resume review -p more", says: "You said: more"},
	{line: "--bg -n gone --json hello", save: map[string]string{"gone": `"task_id": "([^"]+)"`}}, {line: "task watch {gone}"}, {line: "rm gone"},

	{line: "--bg --goal-max ship --json", save: map[string]string{"run": `"workflow_run_id": "([^"]+)"`}},
	{line: "goal-max pause {run}"}, {line: "goal-max add {run} one"}, {line: "goal-max add {run} two"}, {line: "goal-max add {run} three"},
	{line: "goal-max check {run} 1 -- true"}, {line: "goal-max first {run} 2"}, {line: "goal-max postpone {run} 1"},
	{line: "goal-max skip {run} 1"}, {line: "goal-max delete {run} 3"},
	{line: "goal-max list", says: "{run}"}, {line: "goal-max show {run}", says: "ship"}, {line: "goal-max goals {run}", says: "one"},
	{line: "goal-max logs {run}"}, {line: "goal-max resume {run}"}, {line: "goal-max cancel {run}"},

	{line: "hooks list --json", save: map[string]string{"hash": `"approval_hash": "([^"]+)"`}},
	{line: "hooks approve --hash {hash}", says: "pproved"}, {line: "hooks revoke", says: "Forgot"}, {line: "hooks deny", says: "Denied"},
	{line: "mcp add self {exe} mcp serve", says: "Added"}, {line: "mcp list", says: "connected"}, {line: "mcp get self", says: "connected"},
	{line: "mcp logout self"}, {line: "mcp login self", code: 1, says: "OAuth"}, {line: "mcp remove self", says: "Removed"},
	{line: `mcp add-json -s project team {"command":"true"}`, says: "Added"}, {line: "mcp approve team", says: "Approved"}, {line: "mcp deny team", says: "Refused"},
	{line: "mcp add-from-claude-desktop {dir}/desktop.json", in: "all\n", says: "tool"},
	{line: "mcp serve", in: `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}` + "\n", says: "protocolVersion"},

	{line: "plugin validate {dir}/shop", says: "passed"}, {line: "plugin marketplace add {dir}/shop", says: "greet@shop"},
	{line: "plugin install greet@shop", keys: "[y/N]>y Enter", says: "nstalled"}, {line: "plugin list", says: "greet"},
	{line: "plugin disable greet@shop"}, {line: "plugin enable greet@shop"}, {line: "plugin update"}, {line: "plugin configure greet@shop"},
	{line: "skills list", says: "greet"}, {line: "skills path", says: "skills"}, {line: "plugin uninstall greet@shop"},
	{line: "import claude --dry-run"}, {line: "import codex --dry-run", says: "Dry run"}, {line: "import gemini --dry-run"}, {line: "import cursor --dry-run"},

	{line: "remote add lab --url {host} --token-env LAB_TOKEN", says: "lab"}, {line: "remote list", says: "lab"}, {line: "remote test lab", says: "ready"},
	{line: "remote login lab", in: "token-of-the-host\n"},
	{line: "schedule add --daily 09:00 hello", keys: "(y/n)>y Enter"},
	{line: "schedule list --json", save: map[string]string{"schedule": `"id": "([^"]+)"`}},
	{line: "schedule show {schedule}", says: "hello"}, {line: "schedule pause {schedule}"}, {line: "schedule resume {schedule}"},
	{line: "schedule run {schedule}"}, {line: "schedule rm {schedule}"},

	{line: "auto-mode defaults", says: `"allow"`}, {line: "auto-mode config", says: `"allow"`},
	{line: "auto-mode critique", says: "no autoMode rules"}, {line: "auto-mode reset --yes"},
	{line: "trust {project}"}, {line: "sandbox -- sh -c {exit3}", code: 3}, {line: "usage --json", says: `"tokens"`},
	{line: "cleanup --dry-run"}, {line: "purge {project} --dry-run", says: "review"}, {line: "purge --all --yes", says: ""},
	{line: "status", says: "running"}, {line: "doctor", says: "OnlyBash doctor"}, {line: "logs", says: "listening"},
	{line: "web devices"}, {line: "web --addr 127.0.0.1:0", keys: "until you press ctrl+c>C-c"},
	{line: "logout", says: "not signed in"},
	{line: "daemon status", says: "running"}, {line: "daemon logs", says: "listening"}, {line: "daemon ensure", says: "daemon http"}, {line: "daemon key"},
	{line: "restart", says: "restarted"}, {line: "daemon stop", says: "stopped"}, {line: "stop", says: "not running"},
	{line: "daemon new-state", says: "is kept as"}, // the test damages it before
}

// leftOut are the commands without a sensible use here, and why.
var leftOut = map[string]string{
	"attach":      "opens a screen: TestEveryScreenOpens",
	"server":      "runs until it is stopped: it is the host of `remote` below",
	"login":       "signs in at the website, which is out of reach here",
	"setup-token": "signs in at the website, which is out of reach here",
	"update":      "downloads a release",
	"web link":    "needs `onlybash web` beside it: TestEveryScreenOpens",
	"goal-flow":   "is goal-max under its old name",
}

// runsOn are the commands that go on until they are stopped, by what they say then.
var runsOn = map[string]string{"server": "listening", "web": "until you press ctrl+c"}

// crashed is what a Go program says when it ends in a panic, also one that
// the terminal's library caught.
var crashed = regexp.MustCompile(`(?m)^panic: |^fatal error: |goroutine \d+ \[|SIGSEGV|[Cc]aught panic|panic recovered`)

// misprinted is a text that was put together wrongly: a format with too many
// or too few values, and line ends that were quoted.
var misprinted = regexp.MustCompile(`%!\w?\(|[a-z.:]\\n(\\n| |[A-Z])`)

// closedOff makes the walk's programs reach nothing outside this computer and
// open no window on it.
func (w *walk) closedOff() {
	bin := filepath.Join(w.dir, "bin")
	for _, name := range []string{"xdg-open", "open", "ssh", "gh", "docker", "xclip", "xsel", "wl-copy"} {
		w.write(filepath.Join(bin, name), "#!/bin/sh\nexit 1\n")
		if err := os.Chmod(filepath.Join(bin, name), 0o700); err != nil {
			w.t.Fatal(err)
		}
	}
	for i, v := range w.env {
		if path, ok := strings.CutPrefix(v, "PATH="); ok {
			w.env[i] = "PATH=" + bin + ":" + path
		}
	}
	w.env = append(w.env, "HTTP_PROXY=http://127.0.0.1:9", "HTTPS_PROXY=http://127.0.0.1:9", "NO_PROXY=127.0.0.1,localhost", "BROWSER=false", "EDITOR=true")
}

// started runs the program once, without a terminal. It fails the test when
// that crashes, hangs, or leaves a process that is not the daemon.
func (w *walk) started(in string, args ...string) (out string, code int) {
	w.t.Helper()
	line := "onlybash " + strings.Join(args, " ")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, w.exe, args...)
	cmd.Env, cmd.Dir, cmd.Stdin, cmd.WaitDelay = w.env, w.project, strings.NewReader(in), 2*time.Second
	data, err := cmd.CombinedOutput()
	out, code = string(data), cmd.ProcessState.ExitCode()
	switch {
	case ctx.Err() != nil:
		w.t.Errorf("%s: did not end in 30 seconds\n%s", line, out)
	case errors.Is(err, exec.ErrWaitDelay):
		w.t.Errorf("%s: something that it started holds its output open\n%s", line, out)
	case crashed.MatchString(out):
		w.t.Errorf("%s: crashed\n%s", line, out)
	case misprinted.MatchString(out) && !strings.HasPrefix(out, "{") && !strings.HasPrefix(out, "["): // JSON quotes its line ends
		w.t.Errorf("%s: a text is put together wrongly\n%s", line, out)
	case code < 0 || code > 3:
		w.t.Errorf("%s: %v\n%s", line, err, out)
	}
	return out, code
}

// runsUntilStopped starts one of runsOn, waits for what it says, and stops it
// as ctrl+c does.
func (w *walk) runsUntilStopped(says string, args ...string) {
	w.t.Helper()
	out := &safeBuffer{}
	cmd := exec.Command(w.exe, args...)
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = append(slices.Clone(w.env), "ONLYBASH_API_ADDR=127.0.0.1:0"), w.project, out, out
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	line := "onlybash " + strings.Join(args, " ")
	for end := time.Now().Add(waitLimit); !strings.Contains(out.String(), says); time.Sleep(pollEvery) {
		if len(ended) > 0 { // another program may have its port
			if !strings.Contains(out.String(), "address already in use") {
				w.t.Errorf("%s: ended by itself\n%s", line, out)
			}
			return
		}
		if time.Now().After(end) {
			w.t.Errorf("%s: never said %q\n%s", line, says, out)
			break
		}
	}
	_ = cmd.Process.Signal(os.Interrupt)
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		w.t.Errorf("%s: still runs 10 seconds after ctrl+c\n%s", line, out)
		_ = cmd.Process.Kill()
	}
	if crashed.MatchString(out.String()) {
		w.t.Errorf("%s: crashed\n%s", line, out)
	}
}

type safeBuffer struct {
	sync.Mutex
	b bytes.Buffer
}

func (s *safeBuffer) Write(p []byte) (int, error) { s.Lock(); defer s.Unlock(); return s.b.Write(p) }
func (s *safeBuffer) String() string              { s.Lock(); defer s.Unlock(); return s.b.String() }

// offered are the words that the program completes after these.
func (w *walk) offered(words ...string) (list []string) {
	out, _ := w.started("", append(append([]string{"__complete"}, words...), "")...)
	for line := range strings.Lines(out) {
		if word, _, _ := strings.Cut(strings.TrimSpace(line), "\t"); word != "" && word[0] != ':' {
			list = append(list, word)
		}
	}
	return list
}

// commands are all of the program, "agent" and "agent create" alike. A
// command's own are those that it completes and those that its help names.
func (w *walk) commands() (list []string) {
	top := w.offered()
	if len(top) < 30 {
		w.t.Fatalf("the program names only these commands: %q", top)
	}
	for _, name := range top {
		list = append(list, name)
		words := w.offered(name)
		if name == "help" { // they are the commands again
			continue
		}
		help, code := w.started("", name, "--help")
		if code != 0 || !strings.Contains(strings.ToLower(help), "usage") {
			w.t.Errorf("onlybash %s --help: exit code %d\n%s", name, code, help)
		}
		for _, m := range regexp.MustCompile(`(?m)^(?:usage:)? +onlybash `+name+` ([a-z][a-z-]+)\b`).FindAllStringSubmatch(help, -1) {
			words = append(words, m[1])
		}
		slices.Sort(words)
		for _, word := range slices.Compact(words) {
			list = append(list, name+" "+word)
		}
	}
	return list
}

// host is a second OnlyBash server with a home of its own; its address.
func (w *walk) host() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		w.t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	home := filepath.Join(w.dir, "host")
	settings, _ := os.ReadFile(filepath.Join(w.dir, "home", ".onlybash", "settings.json"))
	w.write(filepath.Join(home, ".onlybash", "settings.json"), string(settings))
	out := &safeBuffer{}
	cmd := exec.Command(w.exe, "server", "--addr", addr)
	cmd.Dir, cmd.Stdout, cmd.Stderr = w.project, out, out
	cmd.Env = append(slices.Clone(w.env), "HOME="+home, "ONLYBASH_HOME="+filepath.Join(home, ".onlybash"), "ONLYBASH_API_TOKEN=token-of-the-host")
	if err := cmd.Start(); err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = cmd.Process.Signal(syscall.SIGTERM); _ = cmd.Wait() })
	for end := time.Now().Add(waitLimit); !strings.Contains(out.String(), "listening"); time.Sleep(pollEvery) {
		if time.Now().After(end) {
			w.t.Fatalf("the host never listened:\n%s", out)
		}
	}
	w.env = append(w.env, "LAB_TOKEN=token-of-the-host")
	return "http://" + addr
}

func TestEveryCommandStarts(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	w.closedOff()
	commands := w.commands()
	t.Logf("%d commands: %s", len(commands), strings.Join(commands, ", "))

	covered := func(command string) bool {
		return slices.ContainsFunc(uses, func(u use) bool { return strings.HasPrefix(u.line+" ", command+" ") })
	}
	for _, c := range commands {
		if parent, _, _ := strings.Cut(c, " "); !covered(c) && leftOut[c] == "" && leftOut[parent] == "" {
			t.Errorf("onlybash %s: is new here. Add a sensible use of it to uses, or to leftOut why there is none", c)
		}
	}
	for c := range leftOut {
		if !slices.Contains(commands, c) {
			t.Errorf("leftOut has %q, which is no command", c)
		}
	}

	start := time.Now()
	var wait sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, c := range commands { // they only print
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if out, code := w.started("", append(strings.Fields(c), "--help")...); code != 0 || !strings.Contains(strings.ToLower(out), "usage") {
				t.Errorf("onlybash %s --help: exit code %d\n%s", c, code, out)
			}
		})
	}
	wait.Wait()
	t.Logf("with --help: %v", time.Since(start).Round(time.Millisecond))
	start = time.Now()
	for _, c := range commands {
		if says := runsOn[c]; says != "" {
			w.runsUntilStopped(says, c)
		} else {
			w.started("", strings.Fields(c)...)
		}
	}
	t.Logf("without arguments: %v", time.Since(start).Round(time.Millisecond))

	start = time.Now()
	w.write(filepath.Join(w.project, ".onlybash", "settings.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"true"}]}]}}`)
	w.write(filepath.Join(w.dir, "desktop.json"), `{"mcpServers":{"tool":{"command":"true"}}}`)
	w.write(filepath.Join(w.dir, "home", ".codex", "config.toml"), "model = \"gpt-6-luna\"\n")
	w.write(filepath.Join(w.dir, "shop", ".claude-plugin", "marketplace.json"), `{"name":"shop","owner":{"name":"o"},"plugins":[{"name":"greet","source":"./greet"}]}`)
	w.write(filepath.Join(w.dir, "shop", "greet", ".claude-plugin", "plugin.json"), `{"name":"greet","version":"1.0.0","description":"d"}`)
	w.write(filepath.Join(w.dir, "shop", "greet", "skills", "greet", "SKILL.md"), "---\nname: greet\ndescription: Greets\n---\nSay hello.\n")
	saved := map[string]string{"dir": w.dir, "project": w.project, "exe": w.exe, "exit3": "exit 3", "host": w.host()}
	for _, u := range uses {
		if u.line == "daemon new-state" {
			w.write(filepath.Join(w.dir, "home", ".onlybash", "daemon", "state.json"), "{")
		}
		w.use(u, saved)
	}
	t.Logf("sensible uses: %v", time.Since(start).Round(time.Millisecond))
	w.nothingRuns()
}

// A message to a conversation whose turn is at work is read by that turn, and
// one that waits gets its answer, whenever it comes (card #546).
func TestMsgWhileATurnRuns(t *testing.T) {
	t.Parallel()
	w := newWalk(t)
	gate := filepath.Join(w.dir, "gate")
	if out, code := w.started("", "--bg", "-n", "busy", "--dangerously-skip-permissions", "run: until [ -e "+gate+" ]; do sleep 0.1; done"); code != 0 {
		t.Fatalf("exit code %d\n%s", code, out)
	}
	if out, code := w.started("", "msg", "busy", "first"); code != 0 || !strings.Contains(out, "message queued") {
		said, _ := w.started("", "logs", "busy")
		t.Fatalf("the first message: exit code %d\n%s\n%s", code, out, said)
	}
	var wait sync.WaitGroup
	wait.Go(func() {
		if out, code := w.started("", "msg", "--wait", "busy", "again"); code != 0 || !strings.Contains(out, "You said:") || !strings.Contains(out, "again") {
			t.Errorf("the one that waits: exit code %d\n%s", code, out)
		}
	})
	w.write(gate, "")
	wait.Wait()
	if out, _ := w.started("", "session", "export", "busy"); !regexp.MustCompile(`(?s)You said:.*\bfirst\b`).MatchString(out) {
		t.Errorf("no answer to the first message:\n%s", out)
	}
	w.started("", "stop", "--all")
}

// use starts one use and looks at what it did.
func (w *walk) use(u use, saved map[string]string) {
	w.t.Helper()
	filled := func(s string) string {
		for name, value := range saved {
			s = strings.ReplaceAll(s, "{"+name+"}", value)
		}
		return s
	}
	var args []string
	for _, word := range strings.Fields(u.line) {
		args = append(args, filled(word))
	}
	var out string
	var code int
	if u.keys == "" {
		out, code = w.started(u.in, args...)
	} else {
		p := w.open(100, args...)
		text, keys, _ := strings.Cut(u.keys, ">")
		p.wait(text)
		p.keys(strings.Fields(keys)...)
		p.wait("[exit ")
		out = p.screen()
		_, _ = fmt.Sscanf(out[strings.LastIndex(out, "[exit "):], "[exit %d]", &code)
		if crashed.MatchString(out) {
			p.fail("crashed", out)
		}
	}
	if says := filled(u.says); code != u.code || !strings.Contains(oneLine(out), oneLine(says)) {
		w.t.Errorf("onlybash %s: exit code %d, want %d and %q\n%s", strings.Join(args, " "), code, u.code, says, out)
	}
	for name, pattern := range u.save {
		m := regexp.MustCompile(pattern).FindStringSubmatch(out)
		if m == nil {
			w.t.Fatalf("onlybash %s: says no %s\n%s", strings.Join(args, " "), name, out)
		}
		saved[name] = m[1]
	}
}

// nothingRuns fails when a program of this walk still runs once the daemon is
// stopped, or when the daemon had a panic.
func (w *walk) nothingRuns() {
	w.t.Helper()
	var left []string
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(pollEvery) {
		left = slices.DeleteFunc(w.processes(), func(p string) bool {
			return strings.Contains(p, "tmux") || strings.Contains(p, "sleep 1000") || strings.Contains(p, " server --addr ")
		})
		if len(left) == 0 {
			break
		}
	}
	if len(left) > 0 {
		w.t.Errorf("still running after `onlybash stop`:\n%s", strings.Join(left, "\n"))
	}
	log, _ := os.ReadFile(filepath.Join(w.dir, "home", ".onlybash", "daemon.log"))
	if at := crashed.FindIndex(log); at != nil {
		w.t.Errorf("the daemon had a panic:\n%s", log[at[0]:min(len(log), at[0]+3000)])
	}
}
