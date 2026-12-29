package config

// InterfaceLanguages are the values of interfaceLanguage: "auto" takes the
// one of the locale. internal/i18n has the texts; only the terminal reads
// them, so the names stand here too (TestInterfaceLanguages in internal/tui).
func InterfaceLanguages() []string { return []string{"en", "de", "auto"} }
