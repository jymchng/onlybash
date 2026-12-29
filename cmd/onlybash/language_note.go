package main

import (
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/tui"
)

// languageNote reports whether the interface starts with tui.LanguageNote: for
// a person whose locale is a language of the interface and who has said
// nothing about it, once. A file in the OnlyBash home remembers that.
func languageNote(setting string, getenv func(string) string) bool {
	if setting != "" || tui.LanguageNote(getenv) == "" {
		return false
	}
	path := filepath.Join(config.Home(), "language-notice")
	if _, err := os.Stat(path); err == nil {
		return false
	}
	// Without the file it would come again and again.
	return os.MkdirAll(config.Home(), 0o700) == nil && os.WriteFile(path, nil, 0o600) == nil
}
