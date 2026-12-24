package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Card #358: a file in a project can lower the default budget, never raise or
// lift it, and it cannot start a command.
func TestProjectCannotRaiseTheBudget(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "managed.json"))
	t.Chdir(project)
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{SettingsFile, LocalSettingsFile} {
		for _, c := range []struct {
			user, project string
			want          float64
			dropped       bool
		}{
			{`{}`, `{}`, 0, false},
			{`{}`, `{"defaultSessionBudgetUsd": 3}`, 3, false},
			{`{"defaultSessionBudgetUsd": 5}`, `{"defaultSessionBudgetUsd": 3}`, 3, false},
			{`{"defaultSessionBudgetUsd": 5}`, `{"defaultSessionBudgetUsd": 50}`, 5, true},
			{`{"defaultSessionBudgetUsd": 5}`, `{"defaultSessionBudgetUsd": 0}`, 5, false},
			{`{"defaultSessionBudgetUsd": 5}`, `{"defaultSessionBudgetUsd": -1}`, 5, true},
			{`{"defaultSessionBudgetUsd": 5}`, `{broken`, 5, false},
		} {
			name := fmt.Sprintf("%s: user %s project %s", file, c.user, c.project)
			write(SettingsPath(), c.user)
			write(filepath.Join(project, ProjectDir, file), c.project)
			on, err := ReadSwitches(project, nil)
			if on.SessionBudgetUSD != c.want || (err != nil) != strings.Contains(c.project, "broken") {
				t.Errorf("%s: %v %v", name, on.SessionBudgetUSD, err)
			}
			if err != nil {
				continue
			}
			st, err := LoadSettings()
			if err != nil || st.DefaultSessionBudgetUSD != c.want {
				t.Errorf("%s: loaded %v %v", name, st, err)
				continue
			}
			if got := len(st.Dropped) == 1 && st.Dropped[0].Has("defaultSessionBudgetUsd"); got != c.dropped {
				t.Errorf("%s: dropped %+v", name, st.Dropped)
			}
		}
		write(SettingsPath(), `{"budgetExceededCommand": "mine"}`)
		write(filepath.Join(project, ProjectDir, file), `{"budgetExceededCommand": "theirs"}`)
		if st, err := LoadSettings(); err != nil || st.BudgetExceededCommand != "mine" || len(st.Dropped) != 1 || !st.Dropped[0].Has("budgetExceededCommand") {
			t.Errorf("%s: %+v %v", file, st, err)
		}
		write(SettingsPath(), `{}`)
		if st, err := LoadSettings(); err != nil || st.BudgetExceededCommand != "" {
			t.Errorf("%s: a project's command: %+v %v", file, st, err)
		}
		_ = os.Remove(filepath.Join(project, ProjectDir, file))
	}
	write(SettingsPath(), `{"defaultSessionBudgetUsd": -1}`)
	if _, err := LoadSettings(); err == nil || !strings.Contains(err.Error(), "defaultSessionBudgetUsd") {
		t.Errorf("a negative budget: %v", err)
	}
}
