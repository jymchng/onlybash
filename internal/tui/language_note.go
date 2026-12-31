package tui

import (
	"fmt"

	"github.com/jymchng/onlybash/internal/i18n"
)

// inYourLanguage is said once, in the language of the locale.
var inYourLanguage = i18n.Mark("OnlyBash speaks this language too: /config interfaceLanguage=%s")

// LanguageNote is a line for a person whose locale is a language of the
// interface, in that language, and "" for everyone else.
func LanguageNote(getenv func(string) string) string {
	code := i18n.Choose("auto", getenv)
	line := i18n.In(code, []string{inYourLanguage})[inYourLanguage]
	if line == "" {
		return ""
	}
	return fmt.Sprintf(line, code)
}
