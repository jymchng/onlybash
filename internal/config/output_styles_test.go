package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

type styleHome struct {
	t             *testing.T
	home, project string
}

func newStyleHome(t *testing.T) styleHome {
	t.Helper()
	h := styleHome{t, t.TempDir(), t.TempDir()}
	t.Setenv("HOME", h.home)
	t.Setenv("USERPROFILE", h.home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(h.home, ".onlybash"))
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "managed.json"))
	t.Chdir(t.TempDir())
	return h
}

func (h styleHome) write(data string, path ...string) {
	h.t.Helper()
	p := filepath.Join(path...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h styleHome) git(trust bool) {
	h.t.Helper()
	if out, err := exec.Command("git", "init", "-q", h.project).CombinedOutput(); err != nil {
		h.t.Fatalf("%v %s", err, out)
	}
	if trust {
		trustFolder(h.t, h.project)
	}
}

func style(t *testing.T, dir, name string) *core.OutputStyle {
	t.Helper()
	list, _ := OutputStyles(dir, nil)
	return findStyle(list, name)
}

func TestOutputStyleFiles(t *testing.T) {
	h := newStyleHome(t)
	sub := filepath.Join(h.project, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	h.write("---\nname: Pirate\ndescription: \"Talks\x1b[31m so\"\nkeep-coding-instructions: Yes # mine\n---\n\nSay arr.\n", h.home, ".claude", "output-styles", "p.md")
	h.write("mine", h.home, ".onlybash", "output-styles", "plain.md")
	h.write("---\nname: x\nno end", h.home, ".claude", "output-styles", "broken.md")
	h.write("not mine", h.home, ".claude", "output-styles", "Default.md")
	h.write("my own", h.home, ".claude", "output-styles", "concise.md")
	h.write("top", h.project, ".claude", "output-styles", "shared.md")
	h.write("theirs", h.project, ".claude", "output-styles", "learning.md")
	h.write("project", h.project, ".claude", "output-styles", "plain.md")
	h.write("near", h.project, "a", ".claude", "output-styles", "shared.md")
	h.write("secret", h.home, "secret.md")
	if err := os.Symlink(filepath.Join(h.home, "secret.md"), filepath.Join(h.project, ".claude", "output-styles", "link.md")); err != nil {
		t.Log(err) // Windows
	}
	h.git(false)

	if s := style(t, sub, "pirate"); s == nil || s.Name != "Pirate" || !s.KeepCoding || s.Prompt != "Say arr.\n" || strings.Contains(s.Description, "\x1b") {
		t.Errorf("%+v", s)
	}
	if s := style(t, sub, "broken"); s == nil || s.KeepCoding || !strings.Contains(s.Prompt, "no end") {
		t.Errorf("a header that cannot be read: %+v", s)
	}
	if s := style(t, sub, "default"); s == nil || s.Prompt != "" {
		t.Errorf("the default was replaced: %+v", s)
	}
	if s := style(t, sub, "Concise"); s == nil || s.Prompt != "my own\n" || builtinStyles[2].Prompt == s.Prompt {
		t.Errorf("a file goes before a built-in style: %+v", s)
	}
	for _, name := range []string{"Proactive", "Explanatory", "Learning"} {
		if s := style(t, sub, name); s == nil || !s.KeepCoding || s.Prompt == "" {
			t.Errorf("%s: %+v", name, s)
		}
	}

	// Nothing of a project nobody trusts.
	if s := style(t, sub, "shared"); s != nil {
		t.Errorf("an untrusted project's style: %+v", s)
	}
	if s := style(t, sub, "plain"); s == nil || s.Prompt != "mine\n" {
		t.Errorf("%+v", s)
	}
	if s := style(t, sub, "Learning"); s.Prompt == "theirs\n" {
		t.Error("an untrusted project replaced a built-in style")
	}
	if _, withheld := OutputStyles(sub, nil); !withheld {
		t.Error("nothing says that styles are withheld")
	}
	trustFolder(t, h.project)
	if s := style(t, sub, "shared"); s == nil || s.Prompt != "near\n" {
		t.Errorf("the nearest folder counts: %+v", s)
	}
	if s := style(t, sub, "plain"); s == nil || s.Prompt != "project\n" {
		t.Errorf("the project goes before the person: %+v", s)
	}
	if s := style(t, sub, "link"); s != nil {
		t.Errorf("a link led out of the project: %+v", s)
	}
	if list, withheld := OutputStyles(sub, []string{SourceUser}); withheld || findStyle(list, "shared") != nil || findStyle(list, "Pirate") == nil {
		t.Errorf("--setting-sources user: %+v", list)
	}
}

func TestOutputStyleSetting(t *testing.T) {
	h := newStyleHome(t)
	shared, local := projectSettingsPaths(h.project)
	active := func(flag string, sources ...string) string {
		t.Helper()
		s, problem := ActiveOutputStyle(h.project, sources, &Settings{OutputStyle: flag})
		if problem != "" {
			t.Errorf("problem: %s", problem)
		}
		return s.Name
	}
	want := func(got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("style %s, want %s", got, want)
		}
	}
	h.git(false)
	want(active(""), "default")
	h.write(`{"outputStyle":"Concise"}`, SettingsPath())
	want(active(""), "Concise")
	h.write(`{"outputStyle":"Learning"}`, shared)
	want(active(""), "Concise") // a project nobody trusts does not choose
	trustFolder(t, h.project)
	want(active(""), "Learning")
	if _, err := OutputStyleCommand(h.project, "Proactive"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(local); !strings.Contains(string(data), `"outputStyle": "Proactive"`) {
		t.Errorf("%s", data)
	}
	want(active(""), "Proactive")
	want(active("", SourceUser), "Concise")
	want(active("Explanatory"), "Explanatory")
	h.write(`{"outputStyle":"default"}`, ManagedSettingsPath())
	want(active("Explanatory"), "default")
	if _, err := OutputStyleCommand(h.project, "concise"); err == nil || !strings.Contains(err.Error(), "the style is default") {
		t.Errorf("the administrator's choice hides the new one: %v", err)
	}
	if IgnoredKeys()[SettingsPath()] != nil {
		t.Error("outputStyle is still reported as ignored")
	}
}

// Outside git too, the folder an archive was unpacked to chooses nothing.
func TestUnpackedFolderChoosesNoStyle(t *testing.T) {
	h := newStyleHome(t)
	_, local := projectSettingsPaths(h.project)
	h.write(`{"outputStyle":"Learning"}`, local)
	if s, _ := ActiveOutputStyle(h.project, nil); s.Name != "default" {
		t.Errorf("%s", s.Name)
	}
	if d, ok := UntrustedSettings(h.project); !ok || !d.Has("outputStyle") {
		t.Errorf("not reported: %v", d)
	}
}

func TestOutputStyleCommand(t *testing.T) {
	h := newStyleHome(t)
	h.write("12", h.home, ".claude", "output-styles", "123.md")
	h.write("own", h.project, ".claude", "output-styles", "team.md")
	h.git(false)
	run := func(args string) string {
		t.Helper()
		text, err := OutputStyleCommand(h.project, args)
		if err != nil {
			t.Fatal(err)
		}
		return text
	}
	if text := run(""); !strings.Contains(text, "✔ default") || !strings.Contains(text, "  Concise · ") || !strings.Contains(text, "onlybash trust") || strings.Contains(text, "team") {
		t.Errorf("%s", text)
	}
	if text := run("CONCISE"); !strings.Contains(text, "set to Concise") || !strings.Contains(text, "next message") {
		t.Errorf("%s", text)
	}
	if text := run(""); !strings.Contains(text, "✔ Concise") {
		t.Errorf("%s", text)
	}
	run("123")
	if s, problem := ActiveOutputStyle(h.project, nil); s.Name != "123" || problem != "" {
		t.Errorf("%+v %s", s, problem)
	}
	if _, err := OutputStyleCommand(h.project, "nope"); err == nil || !strings.Contains(err.Error(), "no output style nope") || !strings.Contains(err.Error(), "Explanatory, Learning, 123") {
		t.Errorf("%v", err)
	}
	h.write(`{"outputStyle":"gone"}`, LocalProjectSettingsPath(h.project))
	if s, problem := ActiveOutputStyle(h.project, nil); s.Name != "default" || !strings.Contains(problem, "no output style gone") || !strings.Contains(problem, "Concise") {
		t.Errorf("%+v %s", s, problem)
	}
}
