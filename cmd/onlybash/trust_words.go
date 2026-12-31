package main

// The words of the questions that come before the interface: whether a folder
// is trusted, whether its instruction files may import others, and how to
// sign in. They are in the language of the person's interface, by the rule for
// permission questions: one text without a translation, and the question is in
// English as a whole. A folder that is not trusted yet does not choose the
// language: only the person's own settings and the locale do.

import (
	"fmt"
	"os"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
)

// words are the translations of a question's texts, nil for English.
type words map[string]string

// wordsFor gives the words of a question that has these texts.
func wordsFor(texts []string) words {
	code := i18n.Current() // of an interface that has just made room: /cd
	if code == "en" {
		code = i18n.Choose(config.UserInterfaceLanguage(), os.Getenv)
	}
	return i18n.In(code, texts)
}

// f is fmt.Sprintf with the format in the question's language. The format has
// to be in the question's list (TestQuestionTexts).
func (w words) f(format string, args ...any) string {
	if t, ok := w[format]; ok {
		format = t
	}
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

// yesNo reads an answer to a question that ends in [y/n]: nothing else
// counts. The words of the question's language count next to the English ones.
func (w words) yesNo(text string) folderAnswer {
	switch text {
	case "y", "yes":
		return folderYes
	case "n", "no":
		return folderNo
	}
	if w != nil {
		switch text {
		case w["y"], w["yes"]:
			return folderYes
		case w["n"], w["no"]:
			return folderNo
		}
	}
	return folderLater
}

// trustTexts are those of the questions about a folder and about imports.
var trustTexts = []string{
	i18n.Mark("Do you trust this folder?"),
	i18n.Mark("It is not part of a git checkout, so its settings may not be yours. Yes uses them."),
	i18n.Mark("It is a git repository you have not trusted yet. OnlyBash works with its files and runs git there, and a repository's own git configuration can start programs."),
	i18n.Mark("Yes, I trust this folder"),
	i18n.Mark("Yes, I trust this folder for this session"),
	i18n.Mark("No, go on without these settings"),
	i18n.Mark("No, exit"),
	i18n.Mark("No"),
	i18n.Mark("No, stay in the folder I am in"),
	i18n.Mark("decide later"),
	i18n.Mark("leave"),
	i18n.Mark("Settings files that count after a yes:"),
	i18n.Mark("It has no settings files."),
	i18n.Mark("⚠ cannot be read"),
	i18n.Mark("⚠ can run commands: %s"),
	i18n.Mark("Hooks, plugins and the repository's MCP servers are asked about again before they run."),
	i18n.Mark("Its local settings turn on, unless git tracks the file:"),
	i18n.Mark("It sets:"),
	i18n.Mark("%s cannot be read"),
	i18n.Mark("↑/↓ to choose · enter to confirm · esc to %s"),
	i18n.Mark("Make the window larger to say yes · esc to %s"),
	i18n.Mark("Text is no answer: ↑/↓ to choose, then enter · esc to %s"),
	i18n.Mark("pgup/pgdn for all %d lines"),

	i18n.Mark("%q is a git repository you have not trusted yet.\nOnlyBash works with its files and runs git there. A repository's own git configuration can start programs."),
	i18n.Mark("%q is not part of a git checkout, so its settings may not be yours.\n%q sets:"),
	i18n.Mark("Yes uses these settings, no ignores them."),
	i18n.Mark("Yes works here and does not ask again, no starts nothing."),
	i18n.Mark("Yes works here for this session, no starts nothing."),
	i18n.Mark("Do you trust this folder? [y/n]"),
	i18n.Mark("Please answer y or n, or press Enter to decide later."),
	i18n.Mark("(What was typed before this question does not answer it.)"),
	i18n.Mark("y"), i18n.Mark("yes"), i18n.Mark("n"), i18n.Mark("no"),
	i18n.Mark("Not decided, so nothing was started."),
	i18n.Mark("Not decided. These settings are ignored for now."),
	i18n.Mark("Trusted."),
	i18n.Mark("Not trusted, so nothing was started."),
	i18n.Mark("These settings are ignored. To change that: %s"),

	i18n.Mark("Load files from outside this folder?"),
	i18n.Mark("Load files from outside this folder? [y/n]"),
	i18n.Mark("Instructions from outside the folder, as imports of this project's files or as rules of a folder above it."),
	i18n.Mark("Instruction files of this project import files from outside the folder."),
	i18n.Mark("Yes sends them to the model with every task here, with what they import and whatever such files the project names later. No leaves them out. You are asked once."),
	i18n.Mark("Yes, load them"),
	i18n.Mark("No, leave them out"),
	i18n.Mark("from @%s in %s"),
	i18n.Mark("a rule of %s"),
	i18n.Mark("and %d more"),
	i18n.Mark("Not decided. They are left out for now."),
	i18n.Mark("They are loaded from the next task on."),
	i18n.Mark("They are left out. To change that: onlybash trust"),
}

// signInTexts are those of the question how to sign in.
var signInTexts = []string{
	i18n.Mark("How do you want to sign in?"),
	i18n.Mark("Which provider should OnlyBash use?"),
	i18n.Mark("OnlyBash works with a model of your choice. You can change it at any time."),
	i18n.Mark("ChatGPT account"),
	i18n.Mark("uses your plan, signs in with the browser"),
	i18n.Mark("Anthropic API key"),
	i18n.Mark("OpenAI API key"),
	i18n.Mark("OpenRouter API key"),
	i18n.Mark("models of many companies"),
	i18n.Mark("Another provider"),
	i18n.Mark("lists them all, local ones too"),
	i18n.Mark("you stored a key"),
	i18n.Mark("key in %s"),
	i18n.Mark("runs on this computer, 1 model"),
	i18n.Mark("runs on this computer, %d models"),
	i18n.Mark("API key"),
	i18n.Mark("runs on this computer"),
	i18n.Mark("a server on this computer; does not run now"),
	i18n.Mark("signs in with the browser"),
	i18n.Mark("uses your account there"),
	i18n.Mark("needs an address in the settings"),
	i18n.Mark("Find: %s"),
	i18n.Mark("No provider has this in its name."),
	i18n.Mark("↑/↓ to choose · enter to confirm · esc to leave"),
	i18n.Mark("type to find · ↑/↓ to choose · enter to confirm · esc to go back"),
}
