package tui

import (
	"os"

	"github.com/jymchng/onlybash/internal/i18n"
)

// useLanguage turns the interface to the language of the settings. Only the
// full-screen terminal does so: -p prints for scripts.
func useLanguage(o *Options) {
	i18n.Use(i18n.Choose(o.screen().InterfaceLanguage, os.Getenv))
}
