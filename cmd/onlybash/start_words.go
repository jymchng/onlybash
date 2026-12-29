package main

import "github.com/jymchng/onlybash/internal/i18n"

// The warnings on the first screen are in the language of the interface; the
// same sentences for -p, --bg and other commands stay in English, as those
// never set a language. What a reason from elsewhere would leave half
// translated is in English as a whole (i18n.Whole).

var providerNotReady = i18n.Mark("provider %s is not ready. %s · or pick another with /model")

// Texts of packages that know no languages.
var _ = []string{
	// config.Config.ProviderProblemIn
	i18n.Mark("There is no provider %s. To see them: onlybash config providers"),
	i18n.Mark("Several providers have a key (%s). Choose one: onlybash config set provider %s"),
	i18n.Mark("No model provider is set up. Sign in with ChatGPT: onlybash auth login codex · or store an API key: onlybash auth login anthropic · or see all providers: onlybash config providers"),
	i18n.Mark("ChatGPT is not signed in. Sign in: onlybash auth login codex"),
	i18n.Mark("%[1]s has no address. Set it: onlybash config set providers.%[1]s.baseUrl URL"),
	i18n.Mark("%[1]s has no API key. Store one: onlybash auth login %[1]s"),
	i18n.Mark("%[1]s has no API key. Store one: onlybash auth login %[1]s · or set the variable %[2]s"),
	// config.Dropped.StringIn
	i18n.Mark("settings %s: not known to this version of OnlyBash, so not used: %s. The rest of the file applies"),
	i18n.Mark("settings %s: not used: %s. Reason: %s. To look at them and use them, run: %s"),
	i18n.Mark("settings %s: not used: %s. Reason: %s. To use them, put them in %s"),
	i18n.Mark("and %d more"),
	i18n.Mark(" (user settings only)"),
	i18n.Mark("%s (not committed) or %s"),
	i18n.Mark("a repository cannot set them"),
	i18n.Mark("you have not trusted this folder"),
	i18n.Mark("you have not trusted this folder since these settings changed"),
	i18n.Mark("put it into your own settings: a file in the project cannot set it"),
	i18n.Mark("there is no home folder (is HOME set?), so this is the project's file"),
	i18n.Mark("it cannot be told whether the file came with the repository"),
	i18n.Mark("it cannot be told whether the file came with the repository (only git can be asked)"),
	i18n.Mark("it cannot be told whether the file came with the repository (git failed)"),
	i18n.Mark("git tracks this file, so it counts as the repository's (git rm --cached makes it yours)"),
	// account.Account.EndsSoonIn
	i18n.Mark("The token in %s ends on %s: make a new one with `onlybash setup-token`."),
	i18n.Mark("Your OnlyBash login ends on %s: sign in again with /login or `onlybash login`."),
}
