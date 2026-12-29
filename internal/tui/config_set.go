package tui

// /config key=value: one setting, or several, for the user's own file.

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// configAtOnce are the settings that configChanged takes over.
var configAtOnce = []string{"promptSuggestionEnabled", "awaySummaryEnabled", "autoContinueAtUsageLimit", "copyFullResponse", "copyOnSelect", "prefersReducedMotion",
	"spinnerTipsEnabled", "showTurnDuration", "terminalProgressBarEnabled", "showNotificationPreviews", "askUserQuestionTimeout", "syntaxHighlightingDisabled", "autoScrollEnabled", "wheelScrollAccelerationEnabled", "maxProseWidth", "verbose", "externalEditorContext", "idleCompaction", "interfaceLanguage", "defaultShell"}

// configPair is one key=value of a /config line.
type configPair struct{ key, value string }

// configPairs splits "a=1 b=two words c={"x": 1}": a word with a "=" after a
// name starts the next pair, unless a bracket or a quote is still open.
func configPairs(text string) (pairs []configPair, bad string) {
	depth, quoted, start := 0, false, 0
	var words []string
	cut := func(end int) {
		w := text[start:end]
		name, _, ok := strings.Cut(w, "=")
		if ok && name != "" && !strings.ContainsAny(name, " \t\"'{}[]") || len(words) == 0 {
			words = append(words, w)
		} else {
			words[len(words)-1] += " " + w
		}
	}
	for i := 0; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\\' && quoted:
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			depth--
		case (c == ' ' || c == '\t') && depth <= 0:
			if i > start {
				cut(i)
			}
			start = i + 1
		}
	}
	if start < len(text) {
		cut(len(text))
	}
	for _, w := range words {
		key, value, ok := strings.Cut(w, "=")
		if !ok || key == "" {
			return nil, w
		}
		if n := len(value); n > 1 && value[0] == '"' && value[n-1] == '"' {
			value = value[1 : n-1]
		}
		pairs = append(pairs, configPair{key, value})
	}
	return pairs, ""
}

var configSetUsage = i18n.Mark("Usage: /config key=value, such as /config theme=dark. key= removes a setting. /config --help lists the keys.")

// configSet runs /config with text after it.
func (m *model) configSet(args string) tea.Cmd {
	args = strings.TrimSpace(args)
	if args == "--help" || args == "-h" || args == "help" {
		m.sessionReply("/config "+args, i18n.Look(configSetUsage)+"\n"+i18n.F("Keys: %s", strings.Join(config.SettingKeys(), ", "))+
			"\n"+i18n.T("One inside another is written with a dot: permissions.defaultMode. docs/configuration.md explains them."), false)
		return nil
	}
	if m.opts.RemoteServer {
		m.sessionReply("/config", i18n.T("This session's server has settings of its own: change them there."), true)
		return nil
	}
	pairs, bad := configPairs(args)
	if bad != "" {
		m.sessionReply("/config "+args, i18n.F("Not a key=value pair: %s", bad)+"\n"+i18n.Look(configSetUsage), true)
		return nil
	}
	for _, p := range pairs {
		if config.SecretSetting(p.key, p.value) {
			m.sessionReply("/config "+p.key+"=…", i18n.F("Not saved: %s is a secret, and what is typed here stays on the screen. Use onlybash auth, or an environment variable named in the settings.", p.key), true)
			return nil
		}
	}
	var out []string
	failed := false
	for _, p := range pairs {
		text, err := m.setOne(p)
		if err != nil {
			text, failed = i18n.F("%s is not saved. ", p.key)+m.errText(err, "/config"), true
		}
		out = append(out, text)
	}
	m.sessionReply("/config "+args, strings.Join(out, "\n"), failed)
	return m.configChanged()
}

// configSecret reports whether a typed line is a /config with a secret in it.
func (m *model) configSecret(text string) bool {
	name, args, ok := m.slashLine(text)
	if !ok || fullCommandName(name) != "/config" {
		return false
	}
	pairs, _ := configPairs(strings.TrimSpace(args))
	for _, p := range pairs {
		if config.SecretSetting(p.key, p.value) {
			return true
		}
	}
	return false
}

// setOne saves one setting and says from when it counts.
func (m *model) setOne(p configPair) (string, error) {
	if err := config.SetSetting(p.key, p.value); err != nil {
		return "", err
	}
	text, counts := savedText(p)
	if !counts {
		return text, nil
	}
	switch {
	case p.key == "theme" && p.value != "" && m.showTheme(p.value):
	case p.key == "editorMode" && (p.value == "vim" || p.value == "normal"):
		m.setEditorMode(p.value)
	case p.key == "alwaysThinkingEnabled":
		m.opts.NoThinking = p.value == "false"
	case slices.Contains(configAtOnce, p.key):
	case config.NeedsRestart(p.key):
		text += i18n.T(" The daemon takes it over when it starts again: /restart-daemon.")
	default:
		text += i18n.T(" Turns take it over from the next one, this window when it opens again.")
	}
	return text, nil
}

// savedText says what was saved, and whether that counts here.
func savedText(p configPair) (text string, counts bool) {
	text = i18n.F("Set %s to %s in %s.", p.key, p.value, config.PermissionScopeLabel(config.ScopeUser))
	if p.value == "" {
		text = i18n.F("Removed %s from %s.", p.key, config.PermissionScopeLabel(config.ScopeUser))
	}
	if at, ok := config.OverriddenBy(p.key); ok {
		return text + i18n.F(" It has no effect here: %s sets it too, and counts more.", termtext.Printable(at)), false
	}
	if name := envCounts(p.key); name != "" {
		return text + i18n.F(" It has no effect here: %s is set, and counts more.", name), false
	}
	return text, true
}
