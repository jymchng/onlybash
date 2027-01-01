package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

func effortModel(t *testing.T, settings string) model {
	t.Helper()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "")
	t.Chdir(t.TempDir())
	if settings != "" {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return nextStart(t)
}

// nextStart is a new session with the settings as they are now.
func nextStart(t *testing.T) model {
	t.Helper()
	saved, err := config.LoadEffort(nil)
	if err != nil {
		t.Fatal(err)
	}
	o := plainOpts()
	o.Model, o.Provider, o.SavedEffort = "gpt-5.6", "openai", saved
	return newModel(o)
}

func effortSaid(m *model, args string) string {
	n := len(m.history)
	m.effortCommand(args)
	return strings.Join(strings.Fields(stripANSI(strings.Join(m.history[n:], ""))), " ")
}

func wantIn(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%q does not say %q", got, w)
		}
	}
}

// Card #280: the level chosen with /effort is there at the next start, for
// the model it was chosen for; max and --session are for this session.
func TestEffortIsKept(t *testing.T) {
	m := effortModel(t, "")
	wantIn(t, effortSaid(&m, "status"), "auto (the provider's default)")
	wantIn(t, effortSaid(&m, "high"), "Set effort level to high (saved as your default for gpt-5.6 in new sessions): Comprehensive implementation with extensive testing and documentation")

	next := nextStart(t)
	if got := taskMetadata(&next.opts)["effort"]; got != "high" {
		t.Fatalf("next session's turns carry %q", got)
	}
	wantIn(t, effortSaid(&next, "status"), "Current effort level: high (Comprehensive", "· from: user settings, for this model")
	wantIn(t, stripANSI(strings.Join(next.statusTab(), "\n")), "high (user settings, for this model)")
	next.opts.Model = "other"
	if got := taskMetadata(&next.opts)["effort"]; got != "" {
		t.Fatalf("another model got %q", got)
	}

	for _, args := range []string{"max", "low --session", "--session low"} {
		m = nextStart(t)
		wantIn(t, effortSaid(&m, args), "this session only")
		if got := taskMetadata(&m.opts)["effort"]; !strings.Contains(args, got) || got == "" {
			t.Fatalf("/effort %s: this session carries %q", args, got)
		}
		if got := ptr(nextStart(t)).opts.EffortLevel(); got != "high" {
			t.Fatalf("after /effort %s the next session has %q", args, got)
		}
	}
	wantIn(t, effortSaid(&m, "auto --session"), "Effort level set to auto (this session only) · In force now: high (user settings, for this model)")
	if got := effortSaid(&m, "auto"); !strings.HasSuffix(got, "Effort level set to auto") {
		t.Errorf("auto: %q", got)
	}
	if got := ptr(nextStart(t)).opts.EffortLevel(); got != "" {
		t.Fatalf("after /effort auto the next session has %q", got)
	}
}

// The first of: the variable, /effort, --effort, the settings.
func TestEffortOrder(t *testing.T) {
	m := effortModel(t, `{"effortLevel":"low"}`)
	check := func(level, from string) {
		t.Helper()
		if e := m.opts.effortFor(m.opts.Model); e.level != level || !strings.Contains(e.from, from) {
			t.Fatalf("got %+v, want %q from %q", e, level, from)
		}
	}
	check("low", "user settings, effortLevel")
	m.opts.Effort = "medium"
	check("medium", "--effort")
	effortSaid(&m, "xhigh --session")
	check("xhigh", "chosen in this session")
	wantIn(t, effortSaid(&m, "status"), "Current effort level: xhigh (Deeper", "· from: chosen in this session")
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "max")
	check("max", "ONLYBASH_EFFORT_LEVEL")
	wantIn(t, effortSaid(&m, "low --session"), "In force now: max (ONLYBASH_EFFORT_LEVEL)")
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "unset")
	check("", "ONLYBASH_EFFORT_LEVEL")
	if _, ok := taskMetadata(&m.opts)["effort"]; ok {
		t.Fatal("unset still sends a level")
	}
}

// maxEffortLevel holds whoever asks for more, and /effort says so.
func TestEffortCapIsShown(t *testing.T) {
	m := effortModel(t, `{"maxEffortLevel":"low"}`)
	wantIn(t, effortSaid(&m, "high --session"), "In force now: high", "runs as low")
	m.opts.Effort, m.opts.EffortPicked = "", false
	wantIn(t, effortSaid(&m, "status"), "auto, which runs as low (maxEffortLevel)")
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "unset")
	wantIn(t, effortSaid(&m, "status"), "auto, which runs as low (maxEffortLevel)")
}

func TestEffortSaysWhatItCannotDo(t *testing.T) {
	// A project file outranks the person's.
	m := effortModel(t, "")
	if err := os.MkdirAll(config.ProjectDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.ProjectDir, "settings.json"), []byte(`{"effortLevel":"low"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	wantIn(t, effortSaid(&m, "high"), "new sessions still start with low (project settings, effortLevel)")

	// The user file's effortLevel does not count for a newer Claude model.
	m = effortModel(t, `{"effortLevel":"low"}`)
	m.opts.Model = "claude-opus-5-5"
	wantIn(t, effortSaid(&m, "status"), "Effort level: auto (currently medium)", "effortLevel (low) in user settings is not used for claude-opus-5-5")

	// A file that cannot be saved to: the session has the level all the same.
	m = effortModel(t, "")
	if err := os.WriteFile(config.SettingsPath(), []byte(`{"broken`), 0o600); err != nil {
		t.Fatal(err)
	}
	wantIn(t, effortSaid(&m, "high"), "(this session only), as it could not be saved")
	if m.opts.EffortLevel() != "high" {
		t.Fatal("the level was lost")
	}
}
