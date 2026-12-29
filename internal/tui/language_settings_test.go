package tui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
)

// germanHome is a home folder whose settings ask for German.
func germanHome(t *testing.T) (saved func() string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	file := filepath.Join(home, "settings.json")
	if err := os.WriteFile(file, []byte(`{"interfaceLanguage":"de"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	inGerman(t)
	return func() string { data, _ := os.ReadFile(file); return string(data) }
}

func TestGermanConfig(t *testing.T) {
	saved := germanHome(t)
	m := newModel(plainOpts())
	for _, width := range []int{60, 100} {
		m.width, m.height = width, 40
		for _, tab := range settingsTabs {
			m.openInfo(tab)
			fitsAsEnglish(t, tab, width, func() string { return m.renderInfoSheet(width) })
		}
	}
	// A search finds the word on the screen, the one in the documentation and the key.
	for _, search := range []string{"tipps zeigen", "show tips", "spinnertips"} {
		m.openInfo("Config")
		m.renderInfoSheet(100)
		pressInfo(&m, search)
		if v := stripANSI(m.renderInfoSheet(100)); !strings.Contains(v, "❯ Tipps zeigen:") {
			t.Errorf("%q:\n%s", search, v)
		}
	}
	// What is saved is the same as in English.
	if pressInfo(&m, "enter"); !strings.Contains(saved(), `"spinnerTipsEnabled": false`) || i18n.Current() != "de" {
		t.Errorf("saved %s, the interface is %s", saved(), i18n.Current())
	}
	for _, row := range []string{"nachdenken", "farbschema"} {
		m.openInfo("Config")
		m.renderInfoSheet(100)
		pressInfo(&m, row, "right", "enter")
		if v := stripANSI(m.renderInfoSheet(100)); strings.Contains(v, "nicht gespeichert") {
			t.Errorf("%s:\n%s", row, v)
		}
	}
	if !strings.Contains(saved(), `"theme": `) {
		t.Errorf("the theme with its “(Standard)” was not changed: %s", saved())
	}
}

func TestGermanPermissions(t *testing.T) {
	germanHome(t)
	m := newModel(plainOpts())
	m.opts.AllowedTools, m.opts.DisallowedTools, m.opts.AddDirs = []string{"Bash(ls:*)"}, []string{"WebFetch"}, []string{"/other"}
	for _, width := range []int{60, 100} {
		m.width, m.height = width, 40
		for tab := range allPermTabs {
			m.openPermissions()
			m.permPanel.tab = tab
			fitsAsEnglish(t, allPermTabs[tab], width, func() string { return m.renderPermissionsSheet(width) })
			if tab == permTabAllow || tab == permTabDeny {
				m.permPanel.confirm = &permConfirm{rule: m.permRules(permList(tab))[0]}
				fitsAsEnglish(t, "to delete", width, func() string { return m.renderPermissionsSheet(width) })
			}
		}
		for _, list := range []string{"allow", "ask", "deny"} {
			m.permPanel.form = &permForm{list: list, rule: "Bash(rm *)"}
			fitsAsEnglish(t, list, width, func() string { return m.renderPermissionsSheet(width) })
			if v := stripANSI(m.renderPermissionsSheet(width)); !strings.Contains(v, list) || !strings.Contains(v, "Bash(rm *)") {
				t.Errorf("the rule is not named:\n%s", v)
			}
		}
	}
	// The rule goes where the choice says, by its place and not by its words.
	m.permPanel.form = &permForm{list: "deny", rule: "Bash(rm *)", choice: 2}
	m.permSave()
	rules := config.PermissionRules(".", nil)
	if len(rules) == 0 || rules[0].Rule != "Bash(rm *)" || rules[0].List != "deny" || rules[0].Scope != config.ScopeUser {
		t.Errorf("saved %+v", rules)
	}
}

// Each error names the same things in both languages.
func TestGermanErrors(t *testing.T) {
	inGerman(t)
	m := newModel(plainOpts())
	for _, err := range []error{&client.APIError{Status: http.StatusUnauthorized}, &client.APIError{Status: 500, Message: "it broke"},
		&client.APIError{Status: 404, Code: "Not Found"}, &os.PathError{Op: "open", Path: "/a/file", Err: os.ErrPermission}} {
		for _, remote := range []bool{false, true} {
			m.opts.RemoteServer = remote
			i18n.Use("en")
			english := m.errText(err, "/status")
			i18n.Use("de")
			german := m.errText(err, "/status")
			if german == english {
				t.Errorf("not translated: %s", german)
			}
			for _, word := range []string{"/status", "/restart-daemon", "--token", "it broke", "/a/file"} {
				if strings.Contains(english, word) != strings.Contains(german, word) {
					t.Errorf("%s is not in both:\n%s\n%s", word, english, german)
				}
			}
		}
	}
}
