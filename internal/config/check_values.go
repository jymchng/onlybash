package config

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/skills"
)

// Themes are the names that the setting theme takes, besides custom:NAME.
var Themes = []string{"auto", "dark", "light", "dark-daltonized", "light-daltonized", "dark-contrast", "light-contrast", "dark-ansi", "light-ansi"}

// checkScreen reports values that nothing knows, in the settings of the
// screen, the daemon and updates. The usual value counts instead of them.
func (s *Settings) checkScreen() (found []error) {
	bad := func(key, val, want string) {
		found = append(found, errs.Errorf("%s: %q is not valid (want %s)", key, val, want))
	}
	word := func(key, val string, want ...string) {
		if val != "" && !slices.Contains(want, val) {
			bad(key, val, strings.Join(want, ", "))
		}
	}
	number := func(key string, n int) {
		if n < 0 {
			bad(key, fmt.Sprint(n), "0 or more")
		}
	}
	word("notifySpawner", strings.ToLower(strings.TrimSpace(s.NotifySpawner)), "wake", "queue", "turn")
	word("daemonAutoUpgrade", strings.ToLower(strings.TrimSpace(s.DaemonAutoUpgrade)), "idle", "prompt", "off")
	if !strings.HasPrefix(s.Theme, "custom:") {
		word("theme", s.Theme, Themes...)
	}
	word("editorMode", s.EditorMode, "normal", "vim")
	word("viewMode", s.ViewMode, "default", "verbose", "focus")
	word("defaultShell", s.DefaultShell, "bash", "powershell")
	word("autoUpdatesChannel", s.AutoUpdatesChannel, "latest", "stable")
	if v := s.MinimumVersion; v != "" && !isVersion(v) {
		bad("minimumVersion", v, "a version such as 1.2.3")
	}
	if v := s.AskUserQuestionTimeout; v != "" && v != "never" {
		if d, err := time.ParseDuration(v); err != nil || d <= 0 {
			bad("askUserQuestionTimeout", v, "never, 60s, 5m or 10m")
		}
	}
	if v := s.SpinnerVerbs; v != nil {
		word("spinnerVerbs.mode", v.Mode, "append", "replace")
	}
	if v := s.Spellcheck; v != nil {
		word("spellcheck.checker", v.Checker, "auto", "aspell", "hunspell", "ispell")
	}
	for key, l := range map[string]*StatusLine{"statusLine": s.StatusLine, "fileSuggestion": s.FileSuggestion} {
		if l != nil {
			word(key+".type", l.Type, "command")
		}
	}
	for i, l := range s.FooterLinksRegexes {
		word(fmt.Sprintf("footerLinksRegexes[%d].type", i), l.Type, "regex")
	}
	for _, name := range slices.Sorted(maps.Keys(s.SkillOverrides)) {
		if v := s.SkillOverrides[name]; !knownOverride(v) {
			bad(overrideKey+name, v, "on, "+strings.Join(skills.Modes[1:], ", "))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(s.RemoteHosts)) {
		number("remoteHosts."+name+".maxSessions", s.RemoteHosts[name].MaxSessions)
	}
	number("autoCompactTokens", s.AutoCompactTokens)
	number("bashOutputMaxChars", s.BashOutputMaxChars)
	number("maxOutputTokens", s.MaxOutputTokens)
	if n := s.BackgroundWakeLimit; n != nil {
		number("backgroundWakeLimit", *n)
	}
	return found
}
