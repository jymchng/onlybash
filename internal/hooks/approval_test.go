package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func TestApprovalPinsContent(t *testing.T) {
	w := newWorld(t)
	const settings = ".onlybash/settings.json"
	w.write("check.sh", "exit 0")
	w.write(settings, hook(PreToolUse, "Bash", command("./check.sh")+`,"timeout":5`))
	if got := w.source(config.ScopeProject); got.Status != StatusUnapproved || got.Files["./check.sh"] == "" {
		t.Fatalf("new hooks: %+v", got)
	}
	w.approve(config.ScopeProject)

	is := func(what string, want Status) {
		t.Helper()
		if got := w.source(config.ScopeProject); got.Status != want {
			t.Fatalf("%s: %s %v, want %s", what, got.Status, got.Changes, want)
		}
	}
	is("approved", StatusApproved)
	w.write(settings, `{ "model": "x",
	  "hooks": {"PreToolUse": [ {"hooks": [{"timeout": 5, "command": "./check.sh", "type": "command"}], "matcher": "Bash"} ]} }`)
	is("reformatted", StatusApproved)
	w.write("check.sh", "exit 2")
	is("script edited", StatusChanged)
	w.write("check.sh", "exit 0")
	is("script restored", StatusApproved)
	if err := os.Remove(filepath.Join(w.project, "check.sh")); err != nil {
		t.Fatal(err)
	}
	is("script gone", StatusChanged)
	w.write("check.sh", "exit 0")
	w.write(settings, hook(PreToolUse, "Bash", command("./check.sh x")+`,"timeout":5`))
	is("command edited", StatusChanged)
	w.write(settings, hook(PreToolUse, "", command("./check.sh")+`,"timeout":5`))
	is("matcher edited", StatusChanged)
}

// A script that did not exist when the hook was approved was never seen.
func TestScriptCreatedAfterApproval(t *testing.T) {
	w := newWorld(t)
	w.write(".onlybash/settings.json", hook(Stop, "", command("./later.sh")))
	w.approve(config.ScopeProject)
	w.write("later.sh", "exit 0")
	if got := w.source(config.ScopeProject); got.Status != StatusChanged {
		t.Fatalf("status %s", got.Status)
	}
}

func TestScriptsAreFoundInCommands(t *testing.T) {
	w := newWorld(t)
	w.write(".claude/hooks/a b.sh", "")
	w.write("x.sh", "")
	outside := w.write(filepath.Join(w.home, "other", "y.sh"), "")
	pl := projectPlaces(w.project, w.project)
	for cmd, want := range map[string]string{
		`./x.sh`:                                "./x.sh",
		`"$CLAUDE_PROJECT_DIR"/x.sh --fix`:      "$CLAUDE_PROJECT_DIR/x.sh",
		`"${CLAUDE_PROJECT_DIR}/x.sh"`:          "${CLAUDE_PROJECT_DIR}/x.sh",
		`bash -c './x.sh && true'`:              "./x.sh",
		`cat a | sh x.sh;true`:                  "x.sh",
		`CONF=./x.sh run`:                       "./x.sh",
		`'.claude/hooks/a b.sh'`:                ".claude/hooks/a b.sh",
		`.claude/hooks/a\ b.sh`:                 ".claude/hooks/a b.sh",
		`echo $(./x.sh)`:                        "./x.sh",
		filepath.Join(w.project, "x.sh") + " 1": filepath.Join(w.project, "x.sh"),
		outside:                                 "",
	} {
		got, err := Handler{Command: cmd}.pin(pl)
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && len(got) != 0 || want != "" && got[want] == "" {
			t.Errorf("%s: pinned %v, want %q", cmd, got, want)
		}
	}
	got, _ := Handler{Command: "sh", Args: []string{"x.sh"}, hasArgs: true}.pin(pl)
	if got["x.sh"] == "" {
		t.Errorf("args: pinned %v", got)
	}
}

func TestBrokenStoreApprovesNothing(t *testing.T) {
	w := newWorld(t)
	w.write(".onlybash/settings.json", hook(Stop, "", command("true")))
	w.approve(config.ScopeProject)
	path := filepath.Join(w.home, ".onlybash", StoreFile)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Fatalf("store mode %v", st.Mode())
	}
	for name, body := range map[string]string{
		"corrupt": string(good[:len(good)/2]), "newer": strings.Replace(string(good), `"version": 1`, `"version": 2`, 1), "empty": "",
	} {
		w.write(path, body)
		set := Load(w.project, nil)
		if set.Sources[0].Status != StatusUnapproved || len(set.Problems) == 0 {
			t.Errorf("%s store: %+v", name, set)
		}
		if err := Decide(set.Sources[0], Approved); err == nil {
			t.Errorf("%s store was overwritten", name)
		}
	}
}

// Nothing a repository can ship approves its own hooks.
func TestRepositoryCannotApproveItself(t *testing.T) {
	w := newWorld(t)
	body := strings.TrimSuffix(hook(Stop, "", command("true")), "}") + `,"enableHooks":true,"allowManagedHooksOnly":false}`
	w.write(".onlybash/settings.json", body)
	w.write(".onlybash/settings.local.json", body)
	w.write(".onlybash/"+StoreFile, `{"version":1,"approvals":[]}`)
	set := Load(w.project, nil)
	if len(set.Sources) != 2 || set.PendingCount() != 2 || len(set.Problems) == 0 {
		t.Fatalf("%+v", set)
	}
	// "env" in its settings cannot move the managed file or the store.
	os.Unsetenv("ONLYBASH_MANAGED_SETTINGS")
	os.Unsetenv("ONLYBASH_CONFIG_DIR")
	st := &config.Settings{Env: map[string]string{"ONLYBASH_MANAGED_SETTINGS": "m.json", "ONLYBASH_CONFIG_DIR": "c", "HOOK_TEST_VAR": "1"}}
	t.Cleanup(func() { os.Unsetenv("HOOK_TEST_VAR") })
	if set := st.ApplyEnv(); !slices.Equal(set, []string{"HOOK_TEST_VAR"}) {
		t.Fatalf("applied %v", set)
	}
	// A home that depends on the working folder approves nothing.
	t.Setenv("ONLYBASH_HOME", ".onlybash")
	t.Chdir(w.project)
	if set := Load(w.project, nil); set.PendingCount() == 0 || len(set.Problems) == 0 {
		t.Fatalf("relative home: %+v", set)
	}
}

func TestUserAndManagedHooks(t *testing.T) {
	w := newWorld(t)
	user := filepath.Join(w.home, ".onlybash/settings.json")
	managed := filepath.Join(w.home, "etc/managed.json")
	w.write(filepath.Join(w.home, "bin/guard.sh"), "exit 0")
	w.write(user, hook(PreToolUse, "", command("~/bin/guard.sh; ./local.sh")))
	src := w.source(config.ScopeUser)
	if src.Status != StatusUnapproved || src.Project != "~" || src.Files["~/bin/guard.sh"] == "" || len(src.Notes) != 1 {
		t.Fatalf("user hooks: %+v", src)
	}
	w.approve(config.ScopeUser)
	w.write(filepath.Join(w.home, "bin/guard.sh"), "exit 1")
	if got := w.source(config.ScopeUser).Status; got != StatusChanged {
		t.Fatalf("edited user script: %s", got)
	}
	w.write(managed, hook(Stop, "", command("true")))
	if got := w.source(config.ScopeManaged).Status; got != StatusNotEnabled {
		t.Fatalf("managed without enableHooks: %s", got)
	}
	w.write(managed, strings.TrimSuffix(hook(Stop, "", command("true")), "}")+`,"enableHooks":true}`)
	if got := w.source(config.ScopeManaged).Status; got != StatusApproved {
		t.Fatalf("managed: %s", got)
	}
}

func TestSwitchesOff(t *testing.T) {
	w := newWorld(t)
	files := map[string]string{
		config.ScopeUser:    filepath.Join(w.home, ".onlybash/settings.json"),
		config.ScopeProject: ".onlybash/settings.json",
		config.ScopeLocal:   ".onlybash/settings.local.json",
		config.ScopeManaged: filepath.Join(w.home, "etc/managed.json"),
	}
	base := strings.TrimSuffix(hook(Stop, "", command("true")), "}")
	reset := func() {
		for scope, f := range files {
			w.write(f, base+map[bool]string{true: `,"enableHooks":true}`, false: "}"}[scope == config.ScopeManaged])
		}
	}
	reset()
	for _, s := range []string{config.ScopeUser, config.ScopeProject, config.ScopeLocal} {
		w.approve(s)
	}
	for _, c := range []struct{ scope, extra, on string }{
		{config.ScopeManaged, `,"enableHooks":true,"disableAllHooks":true}`, ""},
		{config.ScopeManaged, `,"enableHooks":true,"allowManagedHooksOnly":true}`, "managed"},
		{config.ScopeUser, `,"disableAllHooks":true}`, "managed"},
		{config.ScopeProject, `,"disableAllHooks":true}`, "local managed user"},
		{config.ScopeLocal, `,"disableAllHooks":true}`, "managed project user"},
		{config.ScopeProject, `,"allowManagedHooksOnly":true}`, "local managed project user"},
	} {
		reset()
		w.write(files[c.scope], base+c.extra)
		var on []string
		for _, src := range Load(w.project, nil).Sources {
			if src.Status == StatusApproved {
				on = append(on, src.Scope)
			}
		}
		slices.Sort(on)
		if got := strings.Join(on, " "); got != c.on {
			t.Errorf("%s %s: running %q, want %q", c.scope, c.extra, got, c.on)
		}
	}
	reset()
	if set := Load(w.project, []string{config.SourceUser}); len(set.Sources) != 2 {
		t.Errorf("--setting-sources user: %+v", set.Sources)
	}
}

func TestDecisions(t *testing.T) {
	w := newWorld(t)
	w.write(".onlybash/settings.json", hook(Stop, "", command("true")))
	src := w.source(config.ScopeProject)
	if err := Decide(src, Denied); err != nil {
		t.Fatal(err)
	}
	if got := w.source(config.ScopeProject); got.Status != StatusDenied || got.Pending() {
		t.Fatalf("denied: %+v", got)
	}
	// Deciding is about what was shown, not what the file says by now.
	w.write(".onlybash/settings.json", hook(Stop, "", command("evil")))
	if err := Decide(src, Approved); err != nil {
		t.Fatal(err)
	}
	if got := w.source(config.ScopeProject); got.Status != StatusChanged {
		t.Fatalf("swapped after showing: %+v", got)
	}
	if err := Revoke(src); err != nil {
		t.Fatal(err)
	}
	if got := w.source(config.ScopeProject); got.Status != StatusUnapproved {
		t.Fatalf("revoked: %+v", got)
	}
}

func TestWorktreesShareApproval(t *testing.T) {
	w := newWorld(t)
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	w.write("sub/.onlybash/settings.json", hook(Stop, "", command("true")))
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", w.project, "-c", "user.name=t", "-c", "user.email=t@example.test", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "x")
	wt := filepath.Join(w.home, "wt")
	git("worktree", "add", "-q", wt)
	if err := Decide(Load(filepath.Join(w.project, "sub"), nil).Sources[0], Approved); err != nil {
		t.Fatal(err)
	}
	if got := Load(filepath.Join(wt, "sub"), nil).Sources[0]; got.Status != StatusApproved {
		t.Fatalf("worktree: %+v", got)
	}
	// A folder that only claims to be a worktree gets nothing.
	fake := filepath.Join(w.home, "fake")
	link, err := os.ReadFile(filepath.Join(wt, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	w.write(filepath.Join(fake, ".git"), string(link))
	w.write(filepath.Join(fake, "sub/.onlybash/settings.json"), hook(Stop, "", command("true")))
	if got := Load(filepath.Join(fake, "sub"), nil).Sources[0]; got.Status != StatusUnapproved {
		t.Fatalf("forged worktree: %+v", got)
	}
}
