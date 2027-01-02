package config

import (
	"strings"
	"testing"
)

// The limit counts in any letter case, in every file and in a model's entry.
func TestEffortLimitInAnyCase(t *testing.T) {
	for _, body := range []string{`{"maxEffortLevel":"LOW"}`, `{"maxEffortLevel":"high","modelSettings":{"m":{"maxEffortLevel":"Low"}}}`} {
		for at := range 3 {
			files := [3]string{}
			files[at] = body
			dir := limitsHome(t, files[0], files[1], files[2])
			if got := EffortCap(dir, nil)("m"); got != "low" {
				t.Errorf("file %d, %s: the limit is %q", at, body, got)
			}
			if _, err := ReadTaskPermissions(dir, nil); err != nil {
				t.Errorf("file %d, %s: %v", at, body, err)
			}
			if got := Limits(true, nil); len(got) > 0 {
				t.Errorf("file %d, %s: %q", at, body, got)
			}
			if at != 1 { // the client's own reading
				if e, err := LoadEffort(nil); err != nil || e.Cap("m") != "low" {
					t.Errorf("file %d, %s: the client has %q %v", at, body, e.Cap("m"), err)
				}
			}
		}
	}
	dir := limitsHome(t, "", "", `{"maxEffortLevel":"MAX"}`)
	if got := EffortCap(dir, nil)("m"); got != "" || len(Limits(true, nil)) > 0 {
		t.Errorf("MAX limits to %q", got)
	}
}

// A word that is no level stops the run when the administrator wrote it, as
// a file that cannot be read does. In other files it is only said.
func TestUnknownEffortLimit(t *testing.T) {
	for _, c := range []struct{ body, key string }{
		{`{"maxEffortLevel":"turbo"}`, "maxEffortLevel"},
		{`{"modelSettings":{"m":{"maxEffortLevel":"turbo"}}}`, "modelSettings.m.maxEffortLevel"},
	} {
		dir := limitsHome(t, "", "", c.body)
		_, run := ReadTaskPermissions(dir, nil)
		_, start := LoadSettings()
		for what, err := range map[string]error{"a run": run, "without the person's files": CheckTaskPermissions(dir, []string{"none"}), "the start": start} {
			if err == nil {
				t.Errorf("%s goes on with %s", what, c.body)
				continue
			}
			if n := strings.Count(err.Error(), ManagedSettingsPath()); n != 1 {
				t.Errorf("%s: %q names the file %d times", what, err, n)
			}
			for _, part := range []string{ManagedSettingsPath(), c.key + `: "turbo"`, "low, medium, high, xhigh, max"} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("%s: %q does not say %q", what, err, part)
				}
			}
		}
		dir = limitsHome(t, c.body, c.body, "")
		if _, err := ReadTaskPermissions(dir, nil); err != nil {
			t.Errorf("the person's %s stops the run: %v", c.body, err)
		}
		if _, err := LoadSettings(); err != nil {
			t.Errorf("the person's %s stops the start: %v", c.body, err)
		}
		if got := strings.Join(Limits(true, nil), "\n"); !strings.Contains(got, c.key+" in "+SettingsPath()+" has no effect") {
			t.Errorf("not said: %q", got)
		}
	}
	dir := limitsHome(t, "", "", `{"maxEffortLevel":"","modelSettings":{"m":{"autoCompactWindow":"auto"}}}`)
	if _, err := ReadTaskPermissions(dir, nil); err != nil {
		t.Errorf("no limit at all: %v", err)
	}
}
