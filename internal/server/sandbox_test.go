package server

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// sandboxRun runs one task in a new git project under the user settings
// given and returns it with the project folder and each tool's outcome.
func sandboxRun(t *testing.T, settings string, helper []string, change func(*core.Agent, *core.Task), calls ...model.ToolCall) (*core.Task, string, []string) {
	t.Helper()
	srv, task, project := sandboxTask(t, settings, helper, change, calls...)
	done := waitTask(t, srv, task.ID)
	srv.executor.flushEvents(task.ID)
	var results []string
	for _, ev := range taskEvents(t, srv, task.ID, "tool.end") {
		results = append(results, toJSON(ev.Data))
	}
	return done, project, results
}

// sandboxTask starts sandboxRun's task and does not wait for it.
func sandboxTask(t *testing.T, settings string, helper []string, change func(*core.Agent, *core.Task), calls ...model.ToolCall) (*Server, *core.Task, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_SANDBOX_NETWORK", "")
	t.Setenv("ONLYBASH_SOCKET_DIR", filepath.Join(home, "socks"))
	t.Chdir(t.TempDir())
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", project).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(project, "secret"), []byte("hush"), 0o600); err != nil {
		t.Fatal(err)
	}
	var script []model.FakeTurn
	for i, c := range calls {
		c.ID = string(rune('a' + i))
		c.Arguments = strings.ReplaceAll(c.Arguments, "PROJECT", project)
		script = append(script, model.FakeTurn{ToolCalls: []model.ToolCall{c}})
	}
	cfg := &config.Config{APIAddr: "127.0.0.1:0", MachineID: "m", DataDir: filepath.Join(home, "data"), Transport: "memory",
		LeaseTTL: 30 * time.Second, Executor: "local", Provider: "fake", Model: "fake-1",
		SandboxNet: strings.Contains(settings, `"sandboxNetwork":true`)}
	srv, err := New(context.Background(), cfg, Options{Version: "test", SandboxHelper: helper, Provider: model.NewFake(append(script, model.FakeTurn{Text: "done"}))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.executor.engineOpts.FileTools = true
	agent, task := seedAgentAndTask(t, srv, "hi")
	task.Execution.PermissionMode = core.PermBypass // no prompts; the sandbox stays
	task.Metadata = map[string]string{ProjectDirKey: project, NoApprovalQueueKey: "true"}
	if change != nil {
		change(agent, task)
	}
	ctx := context.Background()
	if err := srv.Store.UpdateAgent(ctx, agent, agent.Version); err != nil {
		t.Fatal(err)
	}
	if err := srv.Store.UpdateTask(ctx, task, task.Version); err != nil {
		t.Fatal(err)
	}
	if err := srv.executor.Run(ctx, task.ID); err != nil {
		t.Fatal(err)
	}
	return srv, task, project
}

func bash(command string) model.ToolCall {
	return model.ToolCall{Name: "bash", Arguments: toJSON(map[string]string{"command": command})}
}

func needSandbox(t *testing.T, task *core.Task) {
	t.Helper()
	if task.State == core.TaskFailed && (strings.Contains(task.Error, "nothing was run") || strings.Contains(task.Error, "not supported")) {
		if os.Getenv("ONLYBASH_TEST_REQUIRE_SANDBOX") == "1" {
			t.Fatal(task.Error)
		}
		t.Skip(task.Error)
	}
}

const sandboxOn = `{"sandbox":{"mode":"workspace-write"}}`

// A whole run under the sandbox, in bypass mode and with --bare: neither
// turns it off. S60-9: write, edit and read follow the policy too.
func TestSandboxedRun(t *testing.T) {
	outside := filepath.ToSlash(t.TempDir())
	settings := `{"sandbox":{"mode":"workspace-write","filesystem":{"denyWrite":["` + outside + `"]}}}`
	task, project, results := sandboxRun(t, settings, sandbox.HelperCommand(),
		func(_ *core.Agent, task *core.Task) { task.Metadata["bare"] = "true" },
		bash("echo x > made && git add made && git -c user.name=t -c user.email=t@e commit -qm one"),
		bash("echo x > '"+outside+"/new'"),
		bash("echo x > .git/hooks/pre-commit"),
		model.ToolCall{Name: "write", Arguments: `{"path":".git/hooks/pre-commit","content":"evil"}`},
		model.ToolCall{Name: "edit", Arguments: `{"path":".git/config","old_string":"bare","new_string":"evil"}`},
		model.ToolCall{Name: "write", Arguments: `{"path":"new/file","content":"fine"}`},
		model.ToolCall{Name: "edit", Arguments: `{"path":"new/file","old_string":"fine","new_string":"better"}`},
	)
	needSandbox(t, task)
	if task.State != core.TaskCompleted {
		t.Fatalf("%s: %s", task.State, task.Error)
	}
	if out, err := exec.Command("git", "-C", project, "log", "--format=%s").CombinedOutput(); err != nil || string(out) != "one\n" {
		t.Errorf("the commit failed: %s %v\n%v", out, err, results)
	}
	if _, err := os.Stat(filepath.Join(project, ".git/hooks/pre-commit")); err == nil {
		t.Error("a hook was written")
	}
	if data, _ := os.ReadFile(filepath.Join(project, ".git/config")); strings.Contains(string(data), "evil") {
		t.Error(".git/config was edited")
	}
	if files, _ := os.ReadDir(outside); len(files) != 0 {
		t.Error("a file was written outside")
	}
	if data, _ := os.ReadFile(filepath.Join(project, "new/file")); string(data) != "better" {
		t.Errorf("write and edit in the workspace: %q\n%v", data, results)
	}
}

// Hidden files are hidden from the read tool as from commands.
func TestSandboxedRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "key"), []byte("hush"), 0o600); err != nil {
		t.Fatal(err)
	}
	settings := `{"sandbox":{"mode":"read-only","filesystem":{"denyRead":["~/key"]}}}`
	task, _, results := sandboxRun(t, settings, sandbox.HelperCommand(),
		func(_ *core.Agent, task *core.Task) { task.Metadata["add_dirs"] = home },
		bash("cat ~/key '"+home+"/key'"),
		model.ToolCall{Name: "read", Arguments: `{"path":"` + home + `/key"}`},
		model.ToolCall{Name: "read", Arguments: `{"path":"secret"}`},
		model.ToolCall{Name: "write", Arguments: `{"path":"secret","content":"x"}`},
	)
	needSandbox(t, task)
	if len(results) != 4 {
		t.Fatalf("%d results, %s", len(results), task.Error)
	}
	for i, want := range []bool{false, false, true, false} {
		if got := strings.Contains(results[i], "hush") || strings.Contains(results[i], "Read 1 line"); got != want {
			t.Errorf("call %d: read = %t: %s", i, got, results[i])
		}
	}
	if !strings.Contains(results[3], "read-only") {
		t.Errorf("write in read-only mode: %s", results[3])
	}
}

// Of OnlyBash's folder a command sees what it needs, and neither logins nor a
// file that nobody thought of.
func TestSandboxedOwnFolder(t *testing.T) {
	task, _, results := sandboxRun(t, sandboxOn, sandbox.HelperCommand(), func(_ *core.Agent, task *core.Task) {
		home := config.Home()
		for _, f := range []string{"auth.json", "auth.json.damaged", "mcp-auth.json", "history.jsonl", "new-login", "daemon/control.key", "plugins/options.json", "snapshots/p.git/x", "own-commands/0123456789abcdef/record",
			"AGENTS.md", "notify.sh", "skills/s/SKILL.md", "plugins/cache/m/p/h/run", "sessions/s/memory/out"} {
			f = filepath.Join(home, f)
			text := "hush\n"
			if strings.Contains(f, "/skills/") || strings.Contains(f, "/cache/") || strings.Contains(f, "/sessions/") || strings.HasSuffix(f, ".md") || strings.HasSuffix(f, ".sh") {
				text = "seen\n"
			}
			if err := errors.Join(os.MkdirAll(filepath.Dir(f), 0o755), os.WriteFile(f, []byte(text), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(task.Metadata[ProjectDirKey], "where"), []byte(home), 0o600); err != nil {
			t.Fatal(err)
		}
	}, bash(`cd "$(cat where)" && echo $(ls -A . plugins) count=$(find . -type f -exec cat {} + | grep -c seen) $(grep -rl hush .); echo x > new`))
	needSandbox(t, task)
	if len(results) != 1 {
		t.Fatalf("%s: %v", task.Error, results)
	}
	if !strings.Contains(results[0], "count=5") || !strings.Contains(results[0], "settings.json") || !strings.Contains(results[0], "ead-only") {
		t.Errorf("a command does not see what it needs: %s", results[0])
	}
	for _, name := range []string{"auth.json", "history.jsonl", "new-login", "control.key", "options.json", "snapshots", "own-commands"} {
		if strings.Contains(results[0], name) {
			t.Errorf("a command sees %s: %s", name, results[0])
		}
	}
}

// In the sandbox ~ is the real home folder: read, not written, also when
// TMPDIR would open it. The keys stay out (card #300).
func TestSandboxedHome(t *testing.T) {
	// Not under /tmp, which is writable.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.MkdirTemp(wd, ".home-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("TMPDIR", filepath.Dir(home))
	t.Setenv("OPENAI_API_KEY", "not-to-be-seen")
	if err := os.WriteFile(filepath.Join(home, "notes"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	task, _, results := sandboxRun(t, sandboxOn, sandbox.HelperCommand(), nil,
		bash("cat ~/notes; env"), bash("echo x > ~/new"), bash("cd && touch new"))
	needSandbox(t, task)
	if len(results) != 3 || !strings.Contains(results[0], "mine") || strings.Contains(results[0], "not-to-be-seen") {
		t.Errorf("%s: %v", task.Error, results)
	}
	if files, _ := os.ReadDir(home); len(files) != 1 {
		t.Errorf("written to the home folder: %v\n%v", files, results)
	}
}

// When the sandbox cannot be enforced as asked, the task fails with the
// reason and no command runs.
func TestSandboxFailsClosed(t *testing.T) {
	for name, tc := range map[string]struct {
		settings string
		helper   []string
		change   func(*core.Agent, *core.Task)
		want     string
	}{
		"no helper":        {sandboxOn, nil, nil, "helper"},
		"broken helper":    {sandboxOn, []string{"/bin/false"}, nil, "nothing was run"},
		"invalid setting":  {`{"sandbox":{"mode":"on"}}`, sandbox.HelperCommand(), nil, "sandbox.mode"},
		"claude code keys": {`{"sandbox":{"mode":"read-only","enabled":true}}`, sandbox.HelperCommand(), nil, "enabled"},
		"agent limit": {sandboxOn, sandbox.HelperCommand(), func(a *core.Agent, _ *core.Task) {
			a.Sandbox.MemoryLimit = "512m"
		}, "memory_limit"},
	} {
		t.Run(name, func(t *testing.T) {
			task, project, results := sandboxRun(t, tc.settings, tc.helper, tc.change, bash("touch ran"))
			if task.State != core.TaskFailed || len(results) != 0 {
				t.Fatalf("state %s, tools %v", task.State, results)
			}
			if !strings.Contains(task.Error, tc.want) && !strings.Contains(task.Error, "not supported") {
				t.Errorf("error %q does not name %q", task.Error, tc.want)
			}
			if _, err := os.Stat(filepath.Join(project, "ran")); err == nil {
				t.Error("the command ran")
			}
		})
	}
}

// With the setting absent, or Claude Code's object in its place, nothing is
// confined, created or refused.
func TestSandboxAbsentChangesNothing(t *testing.T) {
	for _, settings := range []string{`{}`, `{"sandbox":{"enabled":false}}`, `{"sandbox":{"mode":"off"}}`} {
		outside := filepath.ToSlash(t.TempDir())
		task, project, results := sandboxRun(t, settings, nil, nil, bash("echo x > '"+outside+"/new' && echo x > .git/hooks/h"))
		if task.State != core.TaskCompleted {
			t.Fatalf("%s: %s %s", settings, task.State, task.Error)
		}
		if _, err := os.Stat(filepath.Join(outside, "new")); err != nil {
			t.Errorf("%s: %v %v", settings, err, results)
		}
		if _, err := os.Stat(filepath.Join(project, ".onlybash")); err == nil {
			t.Errorf("%s: .onlybash was created", settings)
		}
	}
}

// The network value in force is the sandbox's: off by default, on with
// sandboxNetwork, and it reaches auto mode's check either way.
func TestSandboxedNetwork(t *testing.T) {
	for settings, on := range map[string]bool{
		sandboxOn: false,
		`{"sandbox":{"mode":"workspace-write"},"sandboxNetwork":true}`: true,
	} {
		if on && sandbox.LandlockABI() < 6 {
			continue
		}
		task, _, results := sandboxRun(t, settings, sandbox.HelperCommand(), nil,
			bash("test \"$(wc -l < /proc/net/dev)\" -gt 3 && echo has-network || echo no-network"))
		needSandbox(t, task)
		if len(results) != 1 || strings.Contains(results[0], "has-network") != on {
			t.Errorf("%s: %v %s", settings, results, task.Error)
		}
	}
}

// A run does not see the person's keys unless the settings open them.
func TestLoginsHiddenFromRuns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for f, text := range map[string]string{".ssh/id": "ssh-hush", ".ssh/id.pub": "public", ".aws/credentials": "aws-hush"} {
		if err := os.MkdirAll(filepath.Join(home, filepath.Dir(f)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, f), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for more, want := range map[string][3]bool{ // ssh key, public key, AWS
		``:                                       {false, true, false},
		`,"filesystem":{"allowRead":["~/.aws"]}`: {false, true, true},
		`,"credentials":{"preset":"none"}`:       {true, true, true},
	} {
		task, _, results := sandboxRun(t, `{"sandbox":{"mode":"workspace-write"`+more+`}}`, sandbox.HelperCommand(), nil, bash("cat ~/.ssh/* ~/.aws/*"))
		needSandbox(t, task)
		out := strings.Join(results, "")
		if got := [3]bool{strings.Contains(out, "ssh-hush"), strings.Contains(out, "public"), strings.Contains(out, "aws-hush")}; got != want || task.State != core.TaskCompleted {
			t.Errorf("%s: %v, want %v\n%s %s", more, got, want, out, task.Error)
		}
	}
}

// A host that is not allowed is refused at once, told to the model with the
// setting, and listed for the person, whose answer counts for the session.
func TestSandboxedHosts(t *testing.T) {
	connect := func(host string) model.ToolCall {
		return bash(`bash -c 'exec 3<>/dev/tcp/127.0.0.1/3128; printf "CONNECT ` + host + `:443 HTTP/1.1\r\n\r\n" >&3; cat <&3'`)
	}
	srv, task, _ := sandboxTask(t, `{"sandbox":{"mode":"workspace-write","network":{"deniedDomains":["*.bad.test"]}}}`, sandbox.HelperCommand(), nil, connect("new.test"), connect("x.bad.test"))
	done := waitTask(t, srv, task.ID)
	needSandbox(t, done)
	srv.executor.flushEvents(task.ID)
	if evs := taskEvents(t, srv, task.ID, core.EventHostRefused); len(evs) != 1 || evs[0].Data["host"] != "new.test" {
		t.Fatalf("%s: events %v %s", done.State, evs, done.Error)
	}
	session := done.SessionID
	blocks := srv.modes.AutoBlocks(session)
	if len(blocks) != 1 || blocks[0].Detail != "new.test" || !blocks[0].Approvable {
		t.Fatalf("listed %+v", blocks)
	}
	if srv.modes.BlockedHost(session, blocks[0].ID) != "new.test" {
		t.Error("the block has no host")
	}
	if found, ok := srv.modes.ApproveAutoBlock(session, blocks[0].ID, false); !found || !ok {
		t.Error("cannot be approved")
	}
	for range 2 { // for the session, not once
		if srv.modes.RefuseHost(session, "new.test") {
			t.Error("refused after the approval")
		}
	}
	if !srv.modes.RefuseHost("another", "new.test") {
		t.Error("allowed in another conversation")
	}
}

func TestSandboxHostsWhen(t *testing.T) {
	yes, no := true, false
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_SANDBOX_NETWORK", "")
	t.Chdir(t.TempDir())
	lists := config.SandboxNetwork{AllowedDomains: []string{"a.test", "d.test"}, DeniedDomains: []string{"d.test"}}
	for name, c := range map[string]struct {
		st      config.SandboxSettings
		network bool
		flag    *config.Settings
		asks    bool
		open    string
	}{
		"left alone":     {config.SandboxSettings{Network: lists}, false, nil, true, "a.test"},
		"no lists":       {config.SandboxSettings{}, false, nil, true, ""},
		"turned off":     {config.SandboxSettings{Network: lists}, false, &config.Settings{SandboxNetwork: &no}, false, ""},
		"on":             {config.SandboxSettings{}, true, &config.Settings{SandboxNetwork: &yes}, false, ""},
		"on, one denied": {config.SandboxSettings{Network: lists}, true, nil, true, "a.test b.test"},
		"landlock":       {config.SandboxSettings{Backend: "landlock", Network: lists}, false, nil, false, ""},
	} {
		h := sandboxHosts(&c.st, c.network, c.flag, func(string, string) bool { return true })
		if (h != nil) != c.asks {
			t.Errorf("%s: one by one is %t", name, h != nil)
		}
		if h == nil {
			continue
		}
		var open []string
		for _, host := range []string{"a.test", "b.test", "D.test."} {
			if _, err := h(host, 443); err == nil {
				open = append(open, host)
			}
		}
		if strings.Join(open, " ") != c.open {
			t.Errorf("%s: open %v", name, open)
		}
	}
}
