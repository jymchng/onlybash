package hooks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// monitored installs a plugin with one monitor, which prints what it knows.
func (w world) monitored(scope string) {
	w.t.Helper()
	src := filepath.Join(w.home, "src", "guard")
	w.write(filepath.Join(src, "monitors", "monitors.json"), `[{"name":"m","description":"d","command":"echo \"$CLAUDE_PLUGIN_ROOT|${CLAUDE_PROJECT_DIR}\"; env"}]`)
	w.plugin("guard", guardHook, scope)
}

func names(set *Set) string {
	var out []string
	for _, m := range set.Monitors {
		out = append(out, m.Plugin+"/"+m.Name)
	}
	return strings.Join(out, " ")
}

// What stops a plugin's hooks stops its monitors, and so does a repository
// that nobody trusts.
func TestSwitchesApplyToMonitors(t *testing.T) {
	w := newWorld(t)
	w.newProject()
	w.monitored(config.PluginScopeUser)
	user, _ := os.ReadFile(config.SettingsPath())
	managed := config.ManagedSettingsPath()
	if got := names(Load(w.project, nil)); got != guardID+"/m" {
		t.Fatalf("approved: %q", got)
	}
	for _, c := range []struct{ name, path, body string }{
		{"user", config.SettingsPath(), `{"disableAllHooks":true,"enabledPlugins":{"` + guardID + `":true}}`},
		{"managed", managed, `{"disableAllHooks":true}`},
		{"managed, unreadable", managed, `{`},
		{"managed only", managed, `{"allowManagedHooksOnly":true}`},
		{"plugin off", managed, `{"enabledPlugins":{"` + guardID + `":false}}`},
		{"off in the project", ".onlybash/settings.json", `{"enabledPlugins":{"` + guardID + `":false}}`},
	} {
		p := w.write(c.path, c.body)
		if got := names(Load(w.project, nil)); got != "" {
			t.Errorf("%s: %q may run", c.name, got)
		}
		_ = os.Remove(p)
		w.write(config.SettingsPath(), string(user))
	}
	if got := names(Load(w.project, []string{"none"})); got != "" {
		t.Errorf("without setting sources: %q", got)
	}
	if out, err := exec.Command("git", "init", "-q", w.project).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got := names(Load(w.project, nil)); got != "" {
		t.Errorf("in a repository that nobody trusts: %q", got)
	}
	q, err := config.AskAboutFolder(w.project)
	if err != nil || q == nil {
		t.Fatal(err, q)
	}
	if err := q.Answer(true); err != nil {
		t.Fatal(err)
	}
	if got := names(Load(w.project, nil)); got != guardID+"/m" {
		t.Errorf("in a trusted repository: %q", got)
	}
}

// The variables are the shell's: a folder's name is no code, and the daemon's
// keys and the variables themselves are not in the program's environment.
func TestMonitorRequest(t *testing.T) {
	w := newWorld(t)
	w.project = filepath.Join(w.project, "it's $(touch hit)")
	w.newProject()
	w.monitored(config.PluginScopeUser)
	t.Setenv("ANTHROPIC_API_KEY", "secret-of-the-daemon")
	m := Load(w.project, nil).Monitors[0]
	ex, req, err := m.Request(w.project, map[string]string{"MINE": "set"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := ex.Exec(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	first, env, _ := strings.Cut(res.Stdout, "\n")
	if first != installedCopy(t)+"|"+w.project {
		t.Errorf("variables: %s", first)
	}
	if exists(filepath.Join(w.project, "hit")) || strings.Contains(env, "secret-of") || strings.Contains(env, "CLAUDE_PLUGIN_ROOT") || !strings.Contains(env, "MINE=set") {
		t.Errorf("environment:\n%s", env)
	}
	w.write(filepath.Join(installedCopy(t), "guard.sh"), "#!/bin/sh\n")
	if _, _, err := m.Request(w.project, nil); err == nil || !strings.Contains(err.Error(), "guard.sh") {
		t.Errorf("a changed plugin: %v", err)
	}
	if got := names(Load(w.project, nil)); got != "" {
		t.Errorf("a changed plugin: %q", got)
	}
}
