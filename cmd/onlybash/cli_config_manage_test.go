package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/daemon"
	"github.com/jymchng/onlybash/internal/model"
)

func configHome(t *testing.T) (home, project string) {
	t.Helper()
	home, project = t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for _, k := range []string{"ONLYBASH_PROVIDER", "ONLYBASH_MODEL", "ONLYBASH_BASE_URL", "ONLYBASH_API_KEY", "ANTHROPIC_BASE_URL", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_MODEL"} {
		t.Setenv(k, "")
	}
	t.Chdir(project)
	return home, project
}

// config check names a variable that the shell and the settings give other
// values, never the values.
func TestConfigCheckNamesEnvOverShell(t *testing.T) {
	home, _ := configHome(t)
	t.Cleanup(config.LeaveFolder)
	t.Setenv("APP_ONE", "shell-secret")
	t.Setenv("APP_TWO", "same")
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"env":{"APP_ONE":"block-secret","APP_TWO":"same","APP_THREE":"new","ONLYBASH_HOME":"/nowhere"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, out, _ := run("config", "check")
	for _, want := range []string{"! APP_ONE: the value in env of ", "! ONLYBASH_HOME: your shell's value counts"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	for _, not := range []string{"secret", "APP_TWO", "APP_THREE"} {
		if strings.Contains(out, not) {
			t.Errorf("%q in\n%s", not, out)
		}
	}
}

// config set refuses invalid values before writing; scopes pick the file;
// get shows the value in effect and what it overrides.
func TestCLIConfigSetGetScopes(t *testing.T) {
	home, project := configHome(t)
	for _, bad := range [][]string{
		{"providers.x.api", "opnai"},
		{"permissions.defaultMode", "yolo"},
		{"providers.x.auth", "nope"},
		{"mode", "wild"},
	} {
		code, _, errOut := run("config", "set", bad[0], bad[1])
		if code == exitOK || !strings.Contains(errOut, "is not valid") || !strings.Contains(errOut, "nothing written") {
			t.Fatalf("set %v: %d %q", bad, code, errOut)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "settings.json")); err == nil {
		t.Fatal("an invalid set wrote the file")
	}
	if code, _, errOut := run("config", "set", "model", "user-model"); code != exitOK {
		t.Fatal(errOut)
	}
	if code, out, errOut := run("config", "set", "--local", "model", "local-model"); code != exitOK || !strings.Contains(out, filepath.Join(".onlybash", "settings.local.json")) {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(project, ".onlybash", "settings.local.json")); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("config", "get", "model")
	if code != exitOK || !strings.HasPrefix(out, "local-model\n") || !strings.Contains(out, "overrides "+filepath.Join(home, "settings.json")+": user-model") {
		t.Fatalf("get:\n%s", out)
	}
	run("config", "set", "providers.gw.apiKey", "sk-secret")
	if _, out, _ := run("config", "get", "providers.gw"); strings.Contains(out, "sk-secret") {
		t.Fatalf("get printed the key:\n%s", out)
	}
	if code, _, _ := run("config", "unset", "--local", "model"); code != exitOK {
		t.Fatal("unset --local")
	}
	if _, out, _ := run("config", "get", "model"); !strings.HasPrefix(out, "user-model\n") {
		t.Fatalf("after unset:\n%s", out)
	}
}

// config check names the file and the bad value in a hand-edited file.
func TestCLIConfigCheck(t *testing.T) {
	home, _ := configHome(t)
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"providers":{"gw":{"api":"opnai","baseUrl":"localhost:4000"}}}`), 0o600)
	code, out, _ := run("config", "check")
	if code == exitOK || !strings.Contains(out, "✗ "+filepath.Join(home, "settings.json")) || !strings.Contains(out, `providers.gw.api: "opnai"`) || !strings.Contains(out, "providers.gw.baseUrl") {
		t.Fatalf("check:\n%s", out)
	}
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"provider":"gw","providers":{"gw":{"api":"anthropic","baseUrl":"http://localhost:4000","auth":"none"}}}`), 0o600)
	if code, out, _ := run("config", "check"); code != exitOK || !strings.Contains(out, "✓ provider gw") || !strings.Contains(out, "ready") {
		t.Fatalf("check ok:\n%s", out)
	}
}

// Rules that can never match are named with their file, by config check and
// at the start; a rule that works is not mentioned.
func TestCLIDeadRules(t *testing.T) {
	home, project := configHome(t)
	t.Setenv("HOME", t.TempDir())
	settings := filepath.Join(home, "settings.json")
	os.WriteFile(settings, []byte(`{"provider":"gw","providers":{"gw":{"api":"anthropic","baseUrl":"http://localhost:4000","auth":"none"}},
		"permissions":{"deny":["Bahs(rm *)","Bash(rm *)","mcp__gh","Grep"],"ask":["Web-Search"],"allow":["Raed"]}}`), 0o600)
	agent := filepath.Join(project, ".claude", "agents", "a.md")
	os.MkdirAll(filepath.Dir(agent), 0o755)
	os.WriteFile(agent, []byte("---\nname: a\ndescription: d\ndisallowedTools: Wirte, Bash\n---\nx\n"), 0o600)
	wd, _ := os.Getwd()
	code, out, _ := run("config", "check")
	for _, want := range []string{
		"⚠ Deny rule Bahs(rm *) in " + settings + " matches no tool, so it refuses nothing. Did you mean Bash(rm *)?\n",
		"⚠ Ask rule Web-Search in " + settings + " matches no tool, so it never asks. Did you mean WebSearch?\n",
		"⚠ Deny rule Grep in " + settings + " names a tool that OnlyBash does not have: commands do its work, so it refuses nothing there.\n",
		"⚠ In the agent file " + filepath.Join(wd, ".claude", "agents", "a.md") + ", disallowedTools Wirte matches no tool, so it refuses nothing. Did you mean Write?\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if code != exitOK || strings.Count(out, "⚠") != 4 {
		t.Errorf("exit %d\n%s", code, out)
	}

	// A server reads its own files, so only the flag is judged here.
	_, url, _ := goalFlowServer(t, model.NewScript())
	code, out, e := run("--bg", "--name", "n", "--model", "m", "--server", url, "--disallowedTools", "Bahs Bash")
	if code != exitOK || strings.Contains(out, "⚠") || strings.Count(e, "⚠") != 1 ||
		!strings.Contains(e, "⚠ Deny rule Bahs in --disallowedTools matches no tool, so it refuses nothing. Did you mean Bash?\n") {
		t.Errorf("start: %d %q %q", code, out, e)
	}
}

// add-provider defines a provider in one step and lists its models.
func TestCLIConfigAddProvider(t *testing.T) {
	home, _ := configHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/models") {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"data":[{"id":"gpt-6-luna"},{"id":"other"}]}`)
	}))
	defer srv.Close()
	code, out, errOut := run("config", "add-provider", "gw", "--api", "anthropic", "--base-url", srv.URL, "--auth", "none", "--use")
	if code != exitOK || !strings.Contains(out, "added provider gw") || !strings.Contains(out, "gw is now the active provider") || !strings.Contains(out, "✓ models: gpt-6-luna, other") {
		t.Fatalf("%d\n%s\n%s", code, out, errOut)
	}
	b, _ := os.ReadFile(filepath.Join(home, "settings.json"))
	for _, want := range []string{`"provider": "gw"`, `"auth": "none"`, `"discoverModels": true`} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("missing %s in\n%s", want, b)
		}
	}
	if code, _, errOut := run("config", "add-provider", "bad", "--api", "grpc", "--base-url", srv.URL); code == exitOK || !strings.Contains(errOut, "is not valid") {
		t.Fatalf("bad api: %d %q", code, errOut)
	}
}

// config set says "restart" for the settings a running daemon reads only at
// its start, and for no other (card #320).
func TestConfigSetRestartHint(t *testing.T) {
	home, _ := configHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{}`) }))
	t.Cleanup(srv.Close)
	lock, _ := json.Marshal(daemon.Lock{PID: os.Getpid(), URL: srv.URL})
	if err := os.WriteFile(filepath.Join(home, "daemon.lock"), lock, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		key, value string
		restart    bool
	}{
		{"notifySpawner", "turn", false},
		{"provider", "openai", false},
		{"model", "m", false},
		{"providers.gw.baseUrl", "http://127.0.0.1:1", false},
		{"permissions.defaultMode", "plan", false},
		{"theme", "dark", false},
		{"env.FOO", "bar", true},
		{"daemonIdleMinutes", "5", true},
		{"logLevel", "debug", true},
		{"goalFlow.maxPhaseAttempts", "3", true},
	} {
		code, out, errOut := run("config", "set", c.key, c.value)
		if code != exitOK || strings.Contains(out, "onlybash restart") != c.restart || c.restart != strings.Contains(out, "still uses the "+c.key) {
			t.Errorf("%s: %d %q %q, restart wanted: %v", c.key, code, out, errOut, c.restart)
		}
	}
	if code, out, errOut := run("config", "add-provider", "gw", "--api", "anthropic", "--base-url", srv.URL, "--auth", "none"); code != exitOK || strings.Contains(out, "restart") {
		t.Errorf("add-provider: %d %q %q", code, out, errOut)
	}
}

// Card #418: a restriction in a skill or agent file that cannot be read is named.
func TestCLIConfigCheckNamesUnreadHeaders(t *testing.T) {
	_, project := configHome(t)
	t.Setenv("HOME", t.TempDir())
	for file, field := range map[string]string{"skills/s/SKILL.md": "disable-model-invocation: maybe", "commands/c.md": "user-invocable: maybe", "agents/a.md": "permissionMode: maybe"} {
		file = filepath.Join(project, ".claude", filepath.FromSlash(file))
		os.MkdirAll(filepath.Dir(file), 0o755)
		os.WriteFile(file, []byte("---\nname: s\ndescription: d\n"+field+"\n---\nx\n"), 0o600)
	}
	_, out, _ := run("config", "check")
	for _, want := range []string{`SKILL.md: disable-model-invocation: "maybe" is not true or false, so it counts as true`, `c.md: user-invocable: "maybe"`, `a.md: permissionMode "maybe"`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}
