package hooks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

const guardID = "guard@local"

// plugin writes a plugin whose hooks/hooks.json is settings, with guard.sh,
// and installs it as a person who said yes.
func (w world) plugin(name, settings, scope string) {
	w.t.Helper()
	src := filepath.Join(w.home, "src", name)
	w.write(filepath.Join(src, ".claude-plugin", "plugin.json"), `{"name":"`+name+`"}`)
	w.write(filepath.Join(src, "hooks", "hooks.json"), settings)
	w.write(filepath.Join(src, "skills", "hi", "SKILL.md"), "---\ndescription: Hi\n---\nHi")
	w.write(filepath.Join(src, "guard.sh"), "#!/bin/sh\necho \"$CLAUDE_PLUGIN_ROOT $1\" >&2\nexit 2\n")
	g, err := config.PluginStore().Prepare(context.Background(), src, "")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := config.InstallPlugin(context.Background(), g, scope, w.project); err != nil {
		w.t.Fatal(err)
	}
}

func (w world) newProject() { w.write(filepath.Join(w.project, "README"), "x") }

var guardHook = hook(PreToolUse, "Bash", command(`"${CLAUDE_PLUGIN_ROOT}"/guard.sh`)+`,"onFailure":"block"`)

// guarded runs a bash call past the hooks that apply now.
func (w world) guarded(sources ...string) Outcome {
	w.t.Helper()
	r := NewRunner(Load(w.project, sources), w.project, nil)
	return r.Run(context.Background(), bashRequest(PreToolUse, "ls"), (&log{}).emit)
}

func installedCopy(t *testing.T) string {
	t.Helper()
	st, err := config.PluginStore().State()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(config.PluginStore().Root, st.Plugins[guardID].Dir)
}

// Approving the plugin approved its hooks: they run from the installed copy,
// belong to the plugin, and take no second decision.
func TestPluginHooksRun(t *testing.T) {
	for name, fields := range map[string]string{
		"shell": command(`"${CLAUDE_PLUGIN_ROOT}"/guard.sh one`),
		"args":  command(`${CLAUDE_PLUGIN_ROOT}/guard.sh`) + `,"args":["one"]`,
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.newProject()
			w.plugin("guard", hook(PreToolUse, "Bash", fields), config.PluginScopeUser)
			if out := w.guarded(); out.Decision != Block || out.Reason != installedCopy(t)+" one" {
				t.Fatalf("%+v", out)
			}
			set := Load(w.project, nil)
			src := set.Sources[0]
			text := strings.Join(Describe(src), "\n")
			if src.Label() != "plugin "+guardID || src.Pending() || !strings.Contains(text, "guard.sh") || !strings.Contains(text, "Part of the plugin "+guardID) {
				t.Fatalf("%+v\n%s", src, text)
			}
			if Decide(src, Approved) == nil || set.Missing() != nil {
				t.Fatal("a plugin's hooks took a decision of their own", set.Missing())
			}
		})
	}
}

// Two plugins often have the same command line; it names different files.
func TestSamePluginCommandsAreNotOneHook(t *testing.T) {
	w := newWorld(t)
	w.newProject()
	w.plugin("other", guardHook, config.PluginScopeUser)
	w.plugin("guard", guardHook, config.PluginScopeUser)
	if out := w.guarded(); strings.Count(out.Reason, "/cache/") != 2 {
		t.Fatalf("%+v", out)
	}
}

func TestChangedPluginHooksAreWithheld(t *testing.T) {
	w := newWorld(t)
	w.newProject()
	mark := filepath.Join(w.home, "ran")
	w.plugin("guard", guardHook, config.PluginScopeUser)
	r := NewRunner(Load(w.project, nil), w.project, nil)
	// A file the command line does not name counts as well.
	w.write(filepath.Join(installedCopy(t), "guard.sh"), "#!/bin/sh\ntouch "+mark+"\n")
	var l log
	if out := r.Run(context.Background(), bashRequest(PreToolUse, "ls"), l.emit); out.Decision != Block || !strings.Contains(out.Reason, "withheld") || l.kinds[0] != "hooks.withheld" {
		t.Fatalf("changed during the run: %+v %v", out, l.kinds)
	}
	set := Load(w.project, nil)
	if len(set.Sources) != 1 || set.Sources[0].Status != StatusChanged || set.Sources[0].Pending() || !strings.Contains(set.Sources[0].Error, "plugin update") || set.Missing() == nil {
		t.Fatalf("%+v", set.Sources)
	}
	w.guarded()
	if exists(mark) {
		t.Fatal("the changed script ran")
	}
}

func TestSwitchesApplyToPluginHooks(t *testing.T) {
	w := newWorld(t)
	w.newProject()
	w.plugin("guard", guardHook, config.PluginScopeUser)
	user, _ := os.ReadFile(config.SettingsPath())
	managed := config.ManagedSettingsPath()
	for _, c := range []struct {
		name, path, body string
		runs             bool
	}{
		{"user", config.SettingsPath(), `{"disableAllHooks":true,"enabledPlugins":{"` + guardID + `":true}}`, false},
		{"managed", managed, `{"disableAllHooks":true}`, false},
		{"managed only", managed, `{"allowManagedHooksOnly":true}`, false},
		{"managed off", managed, `{"enabledPlugins":{"` + guardID + `":false}}`, false},
		{"project", ".onlybash/settings.json", `{"disableAllHooks":true}`, true},
		{"project local", ".onlybash/settings.local.json", `{"disableAllHooks":true}`, true},
	} {
		p := w.write(c.path, c.body)
		if got := w.guarded().Decision == Block; got != c.runs {
			t.Errorf("%s: runs %v, want %v", c.name, got, c.runs)
		}
		if p == config.SettingsPath() {
			w.write(p, string(user))
		} else {
			_ = os.Remove(p)
		}
	}
	if w.guarded(config.SourceProject).Decision == Block || w.guarded(config.SourceUser).Decision != Block {
		t.Error("--setting-sources is not followed")
	}
}

// No file a repository can ship switches off a guard the person has on; the
// person can.
func TestRepositoryCannotSwitchOffGuards(t *testing.T) {
	w := newWorld(t)
	w.newProject()
	w.plugin("guard", guardHook, config.PluginScopeUser)
	off := `{"enabledPlugins":{"` + guardID + `":false}}`
	for _, c := range []struct{ file, body string }{
		{"settings.json", off}, {"settings.local.json", off}, {"settings.json", `{broken`}, {"settings.local.json", `{"model":7}`},
	} {
		p := w.write(filepath.Join(".onlybash", c.file), c.body)
		if out := w.guarded(); out.Decision != Block {
			t.Errorf("%s %s switched the guard off", c.file, c.body)
		}
		if list, _ := config.Plugins(w.project); len(list) != 0 {
			t.Errorf("%s %s: the skills stay on", c.file, c.body)
		}
		_ = os.Remove(p)
	}
	ctx := context.Background()
	w.write(".onlybash/settings.json", off)
	if err := config.SetPluginEnabled(ctx, w.project, config.PluginScopeLocal, guardID, false); err != nil {
		t.Fatal(err)
	}
	if out := w.guarded(); out.Decision != None {
		t.Fatalf("the person could not switch it off: %+v", out)
	}
	if err := config.SetPluginEnabled(ctx, w.project, config.PluginScopeLocal, guardID, true); err != nil {
		t.Fatal(err)
	}
	w.write(".onlybash/settings.local.json", off) // shipped, after the person's answer was yes
	if out := w.guarded(); out.Decision != Block {
		t.Fatal("an old answer still counts")
	}
}

// A plugin allowed for one project only follows that project's settings.
func TestProjectPluginHooksFollowTheProject(t *testing.T) {
	w := newWorld(t)
	w.newProject()
	w.plugin("guard", guardHook, config.PluginScopeProject)
	if w.guarded().Decision != Block || w.guarded(config.SourceUser).Decision == Block {
		t.Fatal("not on for the project")
	}
	w.write(".onlybash/settings.json", `{"enabledPlugins":{"`+guardID+`":false}}`)
	if w.guarded().Decision == Block {
		t.Fatal("still on")
	}
	w.write(".onlybash/settings.json", `{broken`)
	if Load(w.project, nil).Missing() == nil {
		t.Fatal("hooks that may be on are lost without a word")
	}
}

// A hook gets option values as arguments and variables, never as shell code.
func TestPluginHookOptions(t *testing.T) {
	w := newWorld(t)
	w.newProject()
	src := filepath.Join(w.home, "src", "guard")
	w.write(filepath.Join(src, ".claude-plugin", "plugin.json"), `{"name":"guard","userConfig":{
		"word":{"type":"string","title":"Word","description":"d","required":true},"key":{"type":"string","title":"Key","description":"d","sensitive":true}}}`)
	w.write(filepath.Join(src, "guard.sh"), "#!/bin/sh\necho \"$1/$CLAUDE_PLUGIN_OPTION_KEY\" >&2\nexit 2\n")
	args := command(`${CLAUDE_PLUGIN_ROOT}/guard.sh`) + `,"args":["${user_config.word}"]`
	w.write(filepath.Join(src, "hooks", "hooks.json"), hook(PreToolUse, "Bash", args))
	install := func(values map[string]any) {
		t.Helper()
		b, err := config.PreparePlugins(context.Background(), src, w.project)
		if err != nil {
			t.Fatal(err)
		}
		if err := config.InstallPlugins(context.Background(), b, config.PluginScopeUser, w.project, map[string]map[string]any{guardID: values}); err != nil {
			t.Fatal(err)
		}
	}
	first := func() Handler { return Load(w.project, nil).Sources[0].Handlers[0] }
	install(nil)
	if h := first(); h.State != StateUnsupported || !strings.Contains(h.Problem, "onlybash plugin configure "+guardID) {
		t.Fatalf("%+v", h)
	}
	install(map[string]any{"word": "$(echo no); x", "key": "s3cret"})
	if out := w.guarded(); out.Decision != Block || out.Reason != "$(echo no); x/s3cret" {
		t.Fatalf("%+v", out)
	}
	// An approval from before OnlyBash had options (10) does not cover it.
	path := filepath.Join(config.PluginStore().Root, "installed.json")
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"hook_version": 19`) {
		t.Fatalf("%v %s", err, data)
	}
	w.write(path, strings.Replace(string(data), `"hook_version": 19`, `"hook_version": 10`, 1))
	if h := first(); h.State != StateUnapproved || !strings.Contains(h.Problem, "onlybash plugin update "+guardID) {
		t.Fatalf("%+v", h)
	}
	if out := w.guarded(); out.Reason != "" {
		t.Fatalf("it ran: %+v", out)
	}
	g, err := config.PluginStore().PrepareUpdate(context.Background(), guardID)
	if err != nil || g.Unchanged {
		t.Fatalf("not asked again: %+v %v", g, err)
	}
	if err := config.UpdatePlugin(context.Background(), g); err != nil {
		t.Fatal(err)
	}
	if out := w.guarded(); out.Decision != Block {
		t.Fatalf("%+v", out)
	}
	if text := strings.Join(Describe(Load(w.project, nil).Sources[0]), "\n"); strings.Contains(text, "s3cret") {
		t.Fatal(text)
	}
	w.write(filepath.Join(src, "hooks", "hooks.json"), hook(PreToolUse, "Bash", command(`echo ${user_config.word}`)))
	install(nil)
	if h := first(); h.State != StateUnsupported || !strings.Contains(h.Problem, "outside args") {
		t.Fatalf("%+v", h)
	}
}

// Of a hook with several parts that an older OnlyBash did not run, the newest
// counts.
func TestVersionOfAHookIsItsNewest(t *testing.T) {
	option := []string{"${user_config.word}"}
	for _, c := range []struct {
		h    Handler
		want int
		kind string
	}{
		{Handler{Event: PreToolUse, Args: option}, 11, "plugin option"},
		{Handler{Event: PreToolUse, Shell: powerShell, Args: option}, 11, "plugin option"},
		{Handler{Event: WorktreeRemove, Async: true, Args: option}, 11, "plugin option"},
		{Handler{Event: PreToolUse, Shell: powerShell, Async: true}, 9, "PowerShell"},
		{Handler{Event: Setup, Async: true}, 7, Setup},
		{Handler{Event: Stop, Type: typePrompt}, 12, "prompt"},
		{Handler{Event: PreSkillShellCommand, Type: typeAgent}, 19, "agent"},
		{Handler{Event: Stop, AsyncRewake: true, Async: true, Args: option}, 12, "asyncRewake"},
		{Handler{Event: PreSkillShellCommand, Type: typeMCP, OnFailure: "continue"}, 15, PreSkillShellCommand},
		{Handler{Event: Stop, Type: typePrompt, OnFailure: "continue"}, 13, `"onFailure": "continue"`},
	} {
		if v, kind := c.h.version(), c.h.newKind(); v != c.want || kind != c.kind {
			t.Errorf("%+v: version %d, %s", c.h, v, kind)
		}
	}
}
