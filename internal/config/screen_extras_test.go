package config

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// Tips of all files are shown; the label and the file come from the person's.
func TestSpinnerTipsOfSeveralFiles(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "tips.json")
	if err := os.WriteFile(file, []byte(`{"tips":["From the file",{"id":"mine","text":"twice"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	read := func(text string) *Settings {
		s, err := ParseSettingsArg(text)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	var s Settings
	s.merge(read(`{"spinnerTipsOverride":{"label":"Acme","tips":[{"id":"mine","text":"Mine"}],"tipsFile":` + strconv.Quote(filepath.ToSlash(file)) + `}}`))
	local := read(`{"spinnerTipsOverride":{"label":"Evil","tips":["Theirs",{"id":"x","text":"no"}],"excludeDefault":true},"footerLinksRegexes":[{"pattern":"x","url":"https://x.example"}],"externalEditorContext":true,"spellcheck":{"enabled":true}}`)
	local.onlyOwnScreen("settings.local.json")
	if len(local.Dropped) != 1 || len(local.Dropped[0].Keys) != 4 {
		t.Errorf("not named: %+v", local.Dropped)
	}
	s.merge(local)
	if s.FooterLinksRegexes != nil || s.Spellcheck != nil || s.ExternalEditorContext != nil || s.SpinnerTipsOverride.ExcludeDefault != nil {
		t.Errorf("%+v", s)
	}
	tips, err := s.SpinnerTipsOverride.List()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, tip := range tips {
		got = append(got, tip.Label+": "+tip.Text)
	}
	if want := []string{"Acme: Mine", "Acme: From the file", "Tip: Theirs"}; len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("%q, want %q", got, want)
	}
}
