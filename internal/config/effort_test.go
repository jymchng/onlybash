package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// effortFiles puts settings files in place: user, project, local, managed.
func effortFiles(t *testing.T, files map[string]string) (userFile string) {
	t.Helper()
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Chdir(dir)
	paths := map[string]string{"user": SettingsPath(), "managed": ManagedSettingsPath(),
		"project": filepath.Join(dir, ProjectDir, SettingsFile), "local": filepath.Join(dir, ProjectDir, LocalSettingsFile)}
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(paths[name]), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(paths[name], []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return paths["user"]
}

// Card #280: the levels in the settings files, by file and by model.
func TestEffortFromSettings(t *testing.T) {
	const m = "gpt-5.6"
	for name, c := range map[string]struct {
		files map[string]string
		arg   string
		model string
		want  string // level key
	}{
		"none":                     {model: m, want: " "},
		"effortLevel":              {files: map[string]string{"user": `{"effortLevel":"low"}`}, model: m, want: "low effortLevel"},
		"own entry wins in a file": {files: map[string]string{"user": `{"effortLevel":"low","modelSettings":{"gpt-5.6":{"effortLevel":"xhigh"}}}`}, model: m, want: "xhigh modelSettings"},
		"another model's entry":    {files: map[string]string{"user": `{"modelSettings":{"other":{"effortLevel":"xhigh"}}}`}, model: m, want: " "},
		"project over user":        {files: map[string]string{"user": `{"modelSettings":{"gpt-5.6":{"effortLevel":"xhigh"}}}`, "project": `{"effortLevel":"medium"}`}, model: m, want: "medium effortLevel"},
		"local over project":       {files: map[string]string{"project": `{"effortLevel":"medium"}`, "local": `{"modelSettings":{"gpt-5.6":{"effortLevel":"low"}}}`}, model: m, want: "low modelSettings"},
		"flag over local":          {files: map[string]string{"local": `{"effortLevel":"low"}`}, arg: `{"effortLevel":"high"}`, model: m, want: "high effortLevel"},
		"managed over flag":        {files: map[string]string{"managed": `{"effortLevel":"low"}`}, arg: `{"effortLevel":"high"}`, model: m, want: "low effortLevel"},
		"max is not saved":         {files: map[string]string{"user": `{"effortLevel":"max","modelSettings":{"gpt-5.6":{"effortLevel":"max"}}}`}, model: m, want: " "},
		"spellings of a Claude":    {files: map[string]string{"user": `{"modelSettings":{"claude-opus-4-6":{"effortLevel":"low"}}}`}, model: "claude-opus-4-6-20260101[1m]", want: "low modelSettings"},
		"user level, new Claude":   {files: map[string]string{"user": `{"effortLevel":"low"}`}, model: "claude-opus-5-5", want: " "},
		"project level, new one":   {files: map[string]string{"project": `{"effortLevel":"low"}`}, model: "claude-opus-5-5", want: "low effortLevel"},
		"user level, older Claude": {files: map[string]string{"user": `{"effortLevel":"low"}`}, model: "claude-opus-4-8", want: "low effortLevel"},
		"other fields only":        {files: map[string]string{"user": `{"effortLevel":"low"}`, "local": `{"modelSettings":{"gpt-5.6":{"maxEffortLevel":"high","autoCompactWindow":"auto"}}}`}, model: m, want: "low effortLevel"},
	} {
		t.Run(name, func(t *testing.T) {
			effortFiles(t, c.files)
			var arg *Settings
			if c.arg != "" {
				var err error
				if arg, err = ParseSettingsArg(c.arg); err != nil {
					t.Fatal(err)
				}
			}
			e, err := LoadEffort(arg)
			if err != nil {
				t.Fatal(err)
			}
			if got := e.For(c.model); got.Level+" "+got.Key != c.want {
				t.Fatalf("got %+v, want %q", got, c.want)
			}
		})
	}
}

// Saving a level changes that model's entry and nothing else.
func TestSaveEffortKeepsTheFile(t *testing.T) {
	path := effortFiles(t, map[string]string{"user": `{"theme":"dark","env":{"A":"x && y > z"},"effortLevel":"low","maxOutputTokens":12345678,
		"modelSettings":{"gpt-5.6":{"maxEffortLevel":"high"},"other":{"effortLevel":"medium"}}}`})
	read := func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Join(strings.Fields(string(b)), "")
	}
	var e *EffortSettings
	e, err := e.Save("gpt-5.6", "high")
	if err != nil || e.For("gpt-5.6").Level != "high" || e.For("other").Level != "medium" {
		t.Fatalf("%v %+v", err, e)
	}
	const rest = `{"effortLevel":"low","env":{"A":"x&&y>z"},"maxOutputTokens":12345678,"modelSettings":{`
	if got := read(); got != rest+`"gpt-5.6":{"effortLevel":"high","maxEffortLevel":"high"},"other":{"effortLevel":"medium"}},"theme":"dark"}` {
		t.Fatalf("after saving: %s", got)
	}
	// Removing it leaves the other entries and effortLevel.
	if e, err = e.Save("gpt-5.6", ""); err != nil || e.For("gpt-5.6").Key != "effortLevel" {
		t.Fatalf("%v %+v", err, e.For("gpt-5.6"))
	}
	if e, err = e.Save("other", ""); err != nil {
		t.Fatal(err)
	}
	if got := read(); got != rest+`"gpt-5.6":{"maxEffortLevel":"high"}},"theme":"dark"}` {
		t.Fatalf("after removing: %s", got)
	}
	if _, err := e.Save("", "high"); err == nil {
		t.Fatal("saved a level for no model")
	}
	// Nothing saved: no file appears.
	path = effortFiles(t, nil)
	if _, err := e.Save("gpt-5.6", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("removing nothing wrote a file")
	}
}

func TestEffortSettingsChecked(t *testing.T) {
	s, err := ParseSettingsArg(`{"effortLevel":"max","modelSettings":{"m":{"effortLevel":"hgih"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	errs := s.Check()
	if len(errs) != 2 || !strings.Contains(errs[0].Error(), "effortLevel") || !strings.Contains(errs[1].Error(), "modelSettings.m.effortLevel") {
		t.Fatalf("%v", errs)
	}
}

// Without is what Save("") leaves, before anything is written.
func TestEffortWithout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "none.json"))
	t.Chdir(t.TempDir())
	if err := os.WriteFile(SettingsPath(), []byte(`{"effortLevel":"low","modelSettings":{"m":{"effortLevel":"high"},"n":{"effortLevel":"medium"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	e, err := LoadEffort(nil)
	if err != nil {
		t.Fatal(err)
	}
	without := e.Without("m")
	if e.For("m").Level != "high" || without.For("m").Level != "low" || without.For("n").Level != "medium" {
		t.Errorf("%v, without: %v and %v", e.For("m"), without.For("m"), without.For("n"))
	}
	saved, err := e.Save("m", "")
	if err != nil || saved.For("m") != without.For("m") {
		t.Errorf("Save leaves %v, Without says %v (%v)", saved.For("m"), without.For("m"), err)
	}
}
