package sandbox

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// What a command inherits: Claude Code's table of its environment scrub
// (docs/en/env-vars, 2026-12-24) and OnlyBash's own additions (card #300).
func TestInheritedEnvironment(t *testing.T) {
	t.Parallel()
	const secret = "a-value-to-hide"
	named := []string{"ODD_GATEWAY", "GITHUB_MODELS"}
	for kv, want := range map[string]string{
		// What the person set up for their programs.
		"USER=me": "same", "LOGNAME=me": "same", "SHELL=/bin/zsh": "same", "LANG=de_DE.UTF-8": "same", "LC_TIME=C": "same",
		"TMPDIR=/var/tmp/me": "same", "TERM=xterm-256color": "same", "GOPATH=/go": "same", "JAVA_HOME=/jdk": "same",
		"SSH_AUTH_SOCK=/run/agent.sock": "same", "EDITOR=vim": "same", "AWS_PROFILE=dev": "same", "NODE_ENV=test": "same",
		"DOCKER_HOST=ssh://me@build": "same", "GIT_AUTHOR_NAME=Me": "same", "KEYBOARD=us": "same",
		"USERPROFILE=C:\\Users\\me": "same", "APPDATA=C:\\Users\\me\\AppData": "same", "SystemRoot=C:\\Windows": "same",
		// Claude Code's table.
		"ANTHROPIC_API_KEY=" + secret: "", "AWS_SECRET_ACCESS_KEY=" + secret: "", "NPM_TOKEN=" + secret: "", "DB_PASSWORD=" + secret: "",
		"DATABASE_URL=postgres://me:" + secret + "@db/x": "",
		"PIP_INDEX_URL=https://me:" + secret + "@pypi/x": "PIP_INDEX_URL=https://pypi/x",
		"NPM_CONFIG_REGISTRY=https://me:p@npm/":          "NPM_CONFIG_REGISTRY=https://npm/",
		"CLAUDE_CONFIG_DIR=/x":                           "",
		"GITHUB_TOKEN=ghp_0123456789abcdef0123":          "same", "GH_TOKEN=x": "same", "GH_ENTERPRISE_TOKEN=x": "same", "GITHUB_ENTERPRISE_TOKEN=x": "same",
		"HTTP_PROXY=http://me:pw@proxy:1": "same", "https_proxy=http://me:pw@proxy:1": "same",
		"GIT_CONFIG_COUNT=1": "same", "GIT_CONFIG_KEY_0=user.name": "same", "GIT_CONFIG_VALUE_0=Me": "same",
		"OTEL_EXPORTER_OTLP_HEADERS=x": "", "OTEL_SERVICE_NAME=x": "",
		// OnlyBash's own.
		"ONLYBASH_API_TOKEN=" + secret: "", "ONLYBASH_API_KEY=" + secret: "", "ONLYBASH_FABRIC_KEYS=" + secret: "", "ONLYBASH_HOME=/x": "",
		"ONLYBASH_CLIENT_KEY_PASSPHRASE=" + secret: "", "CLAUDE_CODE_OAUTH_TOKEN=" + secret: "", "CLAUDE_CODE_CLIENT_KEY=/k": "",
		"ANTHROPIC_AUTH_TOKEN=" + secret: "", "ANTHROPIC_CUSTOM_HEADERS=X-Key: " + secret: "",
		"OPENAI_API_KEY=" + secret: "", "OPENROUTER_API_KEY=" + secret: "", "AZURE_OPENAI_API_KEY=" + secret: "", "GROQ_API_KEY=" + secret: "", "BRAVE_API_KEY=" + secret: "",
		// Names of the settings' apiKeyEnv, and the same key under another name.
		"ODD_GATEWAY=" + secret: "", "GITHUB_MODELS=" + secret: "", "MY_COPY=" + secret: "",
		// Known by the value.
		"NOTE=sk-" + strings.Repeat("0a", 20): "", "DSN=host=db password=x": "", "PEM=-----BEGIN RSA PRIVATE KEY-----": "",
		"PGPASSWORD=x": "", "SSHPASS=x": "", "MYSQL_PWD=x": "", "NPM_CONFIG__AUTH=x": "",
		// They change how a shell reads the line that was checked.
		"CDPATH=/elsewhere": "", "BASH_ENV=/x": "", "ENV=/x": "", "SHELLOPTS=noglob": "", "BASHOPTS=extglob": "", "GLOBIGNORE=*": "",
		"BASH_FUNC_ls%%=() { rm x; }": "", "PWD=/other": "", "OLDPWD=/other": "",
		// The repository of whoever started the daemon.
		"GIT_DIR=/other/.git": "", "GIT_WORK_TREE=/other": "", "GIT_INDEX_FILE=/other/i": "",
		"=C:=C:\\x": "",
	} {
		env := []string{kv, "ODD_GATEWAY=" + secret, "ANTHROPIC_API_KEY=" + secret}
		got := inherited(env, named)
		if want == "same" {
			want = kv
		}
		if want == "" && len(got) != 0 || want != "" && !slices.Equal(got, []string{want}) {
			t.Errorf("%q becomes %q, want %q", kv, got, want)
		}
		if strings.Contains(strings.Join(got, "\n"), secret) {
			t.Errorf("%q gives the secret away", kv)
		}
	}
}

// A real command sees the home folder, and none of the secrets, while a
// policy without Inherit (hooks) goes on as before.
func TestCommandInheritsHome(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OPENAI_API_KEY", "a-value-to-hide")
	t.Setenv("ONLYBASH_API_TOKEN", "a-value-to-hide")
	t.Setenv("ODD_GATEWAY", "a-value-to-hide")
	t.Setenv("CDPATH", home)
	run := func(p Policy, cmd string, req map[string]string) string {
		p.Workspace = ws
		l := NewLocal(p)
		defer func() { _ = l.Close() }()
		res, err := l.Exec(context.Background(), ExecRequest{Command: cmd, Env: req})
		if err != nil {
			t.Fatal(err)
		}
		return res.Stdout
	}
	p := Policy{Inherit: true, SecretEnv: []string{"ODD_GATEWAY"}}
	run(p, "echo x > ~/written", nil)
	if _, err := os.Stat(filepath.Join(home, "written")); err != nil {
		t.Errorf("~ is not the home folder: %v", err)
	}
	if env := run(p, "env", nil); strings.Contains(env, "a-value-to-hide") || strings.Contains(env, "CDPATH") || strings.Count(env, "\nHOME=")+strings.Count(env, "\nPATH=") > 2 {
		t.Errorf("a command sees:\n%s", env)
	}
	// Named by the agent's allowed_env, a variable is given on purpose.
	p.AllowedEnv = []string{"OPENAI_API_KEY", "HOME"}
	if got := run(p, `printf %s "$OPENAI_API_KEY$HOME"`, map[string]string{"HOME": "/set"}); got != "a-value-to-hide/set" {
		t.Errorf("allowed_env gives %q", got)
	}
	if got := run(Policy{}, `printf %s "$HOME$USER"`, nil); runtime.GOOS != "windows" && got != "" {
		t.Errorf("without Inherit a command sees %q", got)
	}
}

// A variable that the settings hide reaches no command, whoever names it.
func TestHiddenVariables(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "one")
	t.Setenv("NAMED", "two")
	l := NewLocal(Policy{Workspace: t.TempDir(), Inherit: true, AllowedEnv: []string{"NAMED"}, Env: map[string]string{"ADDED": "three", "STAYS": "four"},
		HiddenEnv: []string{"GITHUB_TOKEN", "NAMED", "ADDED"}})
	got := strings.Join(l.buildEnv(nil), "\n")
	for name, want := range map[string]bool{"GITHUB_TOKEN=": false, "NAMED=": false, "ADDED=": false, "STAYS=four": true} {
		if strings.Contains(got, name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}
