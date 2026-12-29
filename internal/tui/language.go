package tui

import (
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/i18n"
)

// useLanguage turns the interface to the language of the settings. Only the
// full-screen terminal and the list of --resume before it do so: -p prints for
// scripts.
func useLanguage(o *Options) {
	i18n.Use(i18n.Choose(o.screen().InterfaceLanguage, os.Getenv))
}

// saidYes reports whether text answers a question that ends in (y/n) with
// yes. The word of the interface's language counts next to the English one.
func saidYes(text string) bool {
	switch a := strings.ToLower(strings.TrimSpace(text)); a {
	case "y", "yes":
		return true
	case "j", "ja":
		return i18n.Current() == "de"
	}
	return false
}
