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

// after runs command as a later command of the conversation would run.
func (r *Runner) after(t *testing.T, command string) string {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", r.SessionEnv()+command)
	cmd.Dir = r.cwd
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Logf("%s: %v", command, err)
	}
	return strings.TrimSpace(string(out))
}

// The files here are named by a pattern: a hook whose command names a file
// is approved with what the file holds.
func TestHooksSetTheEnvironment(t *testing.T) {
	w := newWorld(t)
	w.write("vars", "export A=1\n")
	settings := func(more string) string {
		return `{"hooks":{"SessionStart":[{"hooks":[{` + `"type":"command",` + command(`cat var* >> "$CLAUDE_ENV_FILE"`) + `}` + more + `]}],
			"FileChanged":[{"matcher":".envrc|.env","hooks":[{"type":"command",` + command(`cat .env* >> "$CLAUDE_ENV_FILE"`) + `}]}],
			"Stop":[{"hooks":[{"type":"command",` + command(`echo "${CLAUDE_ENV_FILE-none}" > stop`) + `}]}]}}`
	}
	r := w.ready(settings(`,{"type":"command",` + command(`echo 'export B="$A-2"' >> "$CLAUDE_ENV_FILE"`) + `}`))
	r.EnvDir = filepath.Join(w.home, "session", "env")
	run := func(event, kind string, more map[string]any) {
		var l log
		r.Run(context.Background(), Request{Event: event, Kind: kind, More: more}, l.emit)
	}
	if r.SessionEnv() != "" {
		t.Error("something before any hook ran")
	}
	run(SessionStart, "startup", nil)
	if got := r.after(t, `echo $A $B`); got != "1 1-2" {
		t.Errorf("after SessionStart: %q", got)
	}
	// A hook that runs again replaces what it wrote; a changed file adds to it.
	w.write("vars", "export A=3\n")
	w.write(".envrc", "export C=4\n")
	run(SessionStart, "resume", nil)
	run(FileChanged, ".envrc", map[string]any{"file_path": filepath.Join(w.project, ".envrc")})
	if got := r.after(t, `echo $A $B $C`); got != "3 3-2 4" {
		t.Errorf("later: %q", got)
	}
	run(Stop, "", nil)
	if got, _ := os.ReadFile(filepath.Join(w.project, "stop")); strings.TrimSpace(string(got)) != "none" {
		t.Errorf("another event's hook has %q", got)
	}
	if files, _ := filepath.Glob(filepath.Join(r.EnvDir, "*")); len(files) != 3 {
		t.Errorf("files: %v", files)
	} else if info, _ := os.Stat(files[0]); info.Mode().Perm() != 0o600 {
		t.Errorf("others can read it: %v", info.Mode())
	}
	// Of a hook that is gone, or not approved, nothing is left.
	w.write(".onlybash/settings.json", settings(""))
	unapproved := NewRunner(Load(w.project, nil), w.project, nil)
	unapproved.EnvDir = r.EnvDir
	if got := unapproved.SessionEnv(); got != "" {
		t.Errorf("not approved: %q", got)
	}
	w.approve(config.ScopeProject)
	left := NewRunner(Load(w.project, nil), w.project, nil)
	left.EnvDir = r.EnvDir
	if got := left.after(t, `echo $A $B $C`); got != "3 4" {
		t.Errorf("without the second hook: %q", got)
	}
}

func TestSessionEnvCannotBreakOrMislead(t *testing.T) {
	w := newWorld(t)
	r := w.ready(hook(SessionStart, "", command(`cat var* >> "$CLAUDE_ENV_FILE"`)))
	r.EnvDir = filepath.Join(w.home, "env")
	t.Setenv("ONLYBASH_IN_COMMAND", "1")
	for name, c := range map[string]struct{ vars, command, want string }{
		"declare":      {"declare -x A=\"b c\"\ndeclare -x Z\n", `echo "$A"`, "b c"},
		"direnv":       {`export A=$'it\'s\x20a\ttab; $HOME';export B=$'2';`, `echo "$A" $B`, "it's a\ttab; $HOME 2"},
		"home":         {"export HOME=/elsewhere", `echo $HOME`, w.home},
		"folder":       {"cd /", `pwd -P`, realpath(t, w.project)},
		"own":          {"unset ONLYBASH_IN_COMMAND; export ONLYBASH_MANAGED_SETTINGS=/x", `echo $ONLYBASH_IN_COMMAND $ONLYBASH_MANAGED_SETTINGS`, "1 " + os.Getenv("ONLYBASH_MANAGED_SETTINGS")},
		"exit code":    {"export A=1\nfalse", `echo $?`, "0"},
		"nothing left": {"export A=1", `echo "$__ob_0$__ob_pwd"`, ""},
		"too long":     {"export A=1 #" + strings.Repeat("x", envMost), `echo "[$A]"`, "[]"},
	} {
		w.write("vars", c.vars)
		r.Run(context.Background(), Request{Event: SessionStart, Kind: "startup"}, new(log).emit)
		if got := r.after(t, c.command); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	w.write("vars", `export A="open`)
	r.Run(context.Background(), Request{Event: SessionStart, Kind: "startup"}, new(log).emit)
	if got := r.after(t, "echo the command ran"); !strings.HasSuffix(got, "the command ran") {
		t.Errorf("broken code: %q", got)
	}
}

// A variable that a hook cannot change is named, once.
func TestLeftOutVariablesAreNamed(t *testing.T) {
	w := newWorld(t)
	r := w.ready(hook(SessionStart, "", command(`cat var* >> "$CLAUDE_ENV_FILE"`)))
	r.EnvDir = filepath.Join(w.home, "env")
	said := func(vars string) string {
		w.write("vars", vars)
		text := ""
		r.Run(context.Background(), Request{Event: SessionStart, Kind: "startup"}, func(typ string, d map[string]any) {
			if msg, _ := d["message"].(string); typ == "hook.finished" {
				text = msg
			}
		})
		return text
	}
	for _, c := range []struct{ vars, want string }{
		{"export A=1\nexport MY_HOME=/x\nexport B=HOME=/x\n", ""},
		{"declare -x HOME=\"" + os.Getenv("HOME") + "\"\n", ""}, // all variables, as they are
		{"export A=1; export HOME=/elsewhere\nunset ONLYBASH_HOME\n", "HOME, ONLYBASH_HOME in CLAUDE_ENV_FILE is left out: a hook cannot change it"},
		{"export HOME=/elsewhere\nunset ONLYBASH_HOME\n", ""},
	} {
		if got := said(c.vars); got != c.want {
			t.Errorf("%q: %q, want %q", c.vars, got, c.want)
		}
	}
}

func realpath(t *testing.T, p string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return real
}
