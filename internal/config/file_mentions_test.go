package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/envvar"
)

// A project cannot turn the person's @file mentions off; the person can.
func TestOnlyOwnSettingsTurnMentionsOff(t *testing.T) {
	r := newRepo(t)
	body := `{"env":{"` + envvar.FileMentions + `":"1"}}`
	r.shared(body)
	r.local(body)
	st, err := LoadSettings()
	if err != nil || st.Env[envvar.FileMentions] != "" {
		t.Errorf("a project set it: %v %v", st.Env, err)
	}
	if d := strings.Join(r.dropped(), " "); !strings.Contains(d, envvar.FileMentions) {
		t.Errorf("not said: %q", d)
	}
	if err := os.MkdirAll(filepath.Dir(SettingsPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, err = LoadSettings(); err != nil || st.Env[envvar.FileMentions] != "1" {
		t.Errorf("the person's own: %v %v", st.Env, err)
	}
}
