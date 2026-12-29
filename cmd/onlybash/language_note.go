package main

import (
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
)

// inYourLanguage is said once, in the language of the locale.
var inYourLanguage = i18n.Mark("OnlyBash speaks this language too: /config interfaceLanguage=%s")

// languageNote is a line for a person whose locale is a language of the
// interface and who has said nothing about it, once: a file in the OnlyBash
// home remembers that it was shown.
func languageNote(setting string, getenv func(string) string) string {
	if setting != "" {
		return ""
	}
	code := i18n.Choose("auto", getenv)
	path := filepath.Join(config.Home(), "language-notice")
	if _, err := os.Stat(path); code == "en" || err == nil {
		return ""
	}
	w := words(i18n.In(code, []string{inYourLanguage}))
	if w == nil || os.MkdirAll(config.Home(), 0o700) != nil || os.WriteFile(path, nil, 0o600) != nil {
		return "" // it would come again and again
	}
	return w.f(inYourLanguage, code)
}
