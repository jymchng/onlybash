package main

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/tui"
)

// speaks sets interfaceLanguage in the person's own settings.
func speaks(t *testing.T, code string) (project string) {
	t.Helper()
	_, project = configHome(t)
	if err := config.SetSetting("interfaceLanguage", code); err != nil {
		t.Fatal(err)
	}
	return project
}

// Every text of the questions before the interface is in their lists: one
// that is not would stay in English in the middle of the others.
func TestQuestionTexts(t *testing.T) {
	texts := slices.Concat(trustTexts, signInTexts)
	used := regexp.MustCompile(`\.f\(("(?:[^"\\]|\\.)*")`)
	n := 0
	for _, name := range []string{"trust_dialog.go", "cli_trust.go", "cli_trust_imports.go", "first_signin.go"} {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range used.FindAllSubmatch(src, -1) {
			text, err := strconv.Unquote(string(m[1]))
			if err != nil {
				t.Fatal(err)
			}
			if n++; !slices.Contains(texts, text) {
				t.Errorf("%s: %q is not in the list of its question", name, text)
			}
		}
	}
	if n < 50 {
		t.Errorf("only %d texts found", n)
	}
	for _, c := range append(slices.Clone(signInWays), otherProvider) {
		if !slices.Contains(signInTexts, c.label) || c.about != "" && !slices.Contains(signInTexts, c.about) {
			t.Errorf("%q, %q: not in the list", c.label, c.about)
		}
	}
	for _, text := range []string{importsMean, "No", "No, stay in the folder I am in"} {
		if !slices.Contains(trustTexts, text) {
			t.Errorf("%q: not in the list", text)
		}
	}
	for _, l := range i18n.Languages {
		if l.Code != "en" && (i18n.In(l.Code, trustTexts) == nil || i18n.In(l.Code, signInTexts) == nil) {
			t.Errorf("%s: a question before the interface is in English", l.Code)
		}
	}
}

// The questions in German: nothing of them is in English, they fit where the
// English ones do, and the answers are the same keys.
func TestQuestionsInGerman(t *testing.T) {
	speaks(t, "de")
	repository := aRepository()
	repository.Files = []config.FolderFile{{Path: ".onlybash/settings.local.json", Runs: []string{"env", "hooks"}}, {Path: ".mcp.json", Problem: true}}
	repository.Lines, repository.Unread = []string{"f: env.A = b"}, []string{"/work/app/x.json"}
	home := &config.FolderQuestion{Folder: "/home/me", Repository: true, Session: true}
	folder := &config.FolderQuestion{Folder: "/work/plain", Lines: []string{"env.A = b"}}
	r := lipgloss.NewRenderer(io.Discard)
	outside := []memory.Loaded{{File: memory.File{Root: "/home/me", Name: "a.md"}, Named: "~/a.md", From: "/work/app/CLAUDE.md"}, {File: memory.File{Root: "/w", Name: "b.md", Above: true}, From: "/w"}}
	for name, dialog := range map[string]func() *trustDialog{
		"repository":  func() *trustDialog { return newTrustDialog(repository, "", r) },
		"home":        func() *trustDialog { return newTrustDialog(home, "", r) },
		"folder":      func() *trustDialog { return newTrustDialog(folder, "", r) },
		"another one": func() *trustDialog { return newTrustDialog(folder, "No, stay in the folder I am in", r) },
		"imports":     func() *trustDialog { return importsDialog("/work/app", outside, r) },
	} {
		for _, size := range [][2]int{{100, 30}, {60, 30}} {
			run := &dialogRun{trustDialog: dialog(), at: time.Unix(1e9, 0)}
			run.now = func() time.Time { return run.at }
			run.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			run.wait()
			view := ansi.Strip(run.View())
			words := " " + strings.Join(strings.Fields(view), " ") + " "
			if regexp.MustCompile(` (the|you|your|this|folder|yes|Yes|No|to|esc to) `).MatchString(words) || !strings.Contains(view, "❯ Nein, ") || !strings.Contains(view, "Ja, ") {
				t.Errorf("%s, %v:\n%s", name, size, view)
			}
			for _, l := range strings.Split(view, "\n") {
				if ansi.StringWidth(l) > size[0] {
					t.Errorf("%s, %v: too wide: %q", name, size, l)
				}
			}
			if run.press(down, enter); !run.fits || run.answer != folderYes {
				t.Errorf("%s, %v: fits %t, answer %d", name, size, run.fits, run.answer)
			}
		}
	}
}

// A folder has no say in the language of the question about it.
func TestFolderDoesNotChooseTheLanguage(t *testing.T) {
	_, project := configHome(t)
	for _, name := range []string{"settings.json", "settings.local.json"} {
		path := filepath.Join(project, ".onlybash", name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"interfaceLanguage":"de","env":{"A":"b"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if wordsFor(trustTexts) != nil {
		t.Error("the folder's settings chose the language")
	}
}

// On a line, the words of the language answer as well as the English ones,
// and only where the question is in that language.
func TestAnswersOnALine(t *testing.T) {
	speaks(t, "de")
	german := wordsFor(trustTexts)
	for text, want := range map[string][2]folderAnswer{
		"j": {folderYes, folderLater}, "ja": {folderYes, folderLater}, "nein": {folderNo, folderLater},
		"y": {folderYes, folderYes}, "yes": {folderYes, folderYes}, "n": {folderNo, folderNo}, "": {folderLater, folderLater}, "jawohl": {folderLater, folderLater},
	} {
		if got := [2]folderAnswer{german.yesNo(text), words(nil).yesNo(text)}; got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	in := &person{answers: &answers{Reader: bufio.NewReader(strings.NewReader("ja\n")), tty: (*os.File)(nil)}}
	var w bytes.Buffer
	showFolder(aRepository(), in.words(), &w)
	if askOnLine(aRepository(), in, &w) != folderYes || !strings.Contains(w.String(), "Vertraust du diesem Ordner? [j/n]") || strings.Contains(w.String(), "you") {
		t.Errorf("%s", w.String())
	}
	in.Reader = bufio.NewReader(strings.NewReader("ja\n"))
	w.Reset()
	if askFolder(aRepository(), in, &w, &w) != folderYes || !strings.HasSuffix(w.String(), "Vertraut.\n") {
		t.Errorf("%s", w.String())
	}
	in.no = "No" // onlybash trust
	if in.words() != nil {
		t.Error("the command does not speak English")
	}
}

// The line about the locale's language comes once, and only to a person who
// has not said which language they want.
func TestLanguageNote(t *testing.T) {
	configHome(t)
	german := func(name string) string { return map[string]string{"LANG": "de_AT.UTF-8"}[name] }
	if languageNote("en", german) {
		t.Error("they chose English")
	}
	if languageNote("", func(string) string { return "en_US.UTF-8" }) {
		t.Error("an English locale")
	}
	if n := tui.LanguageNote(german); !languageNote("", german) || n != "OnlyBash gibt es auch auf Deutsch: /config interfaceLanguage=de" {
		t.Errorf("%q", n)
	}
	if languageNote("", german) {
		t.Error("again")
	}
}

// A start warning is in one language: with a reason that has no translation
// all of it is in English.
func TestStartWarningsInGerman(t *testing.T) {
	configHome(t)
	i18n.Use("de")
	t.Cleanup(func() { i18n.Use("en") })
	cfg := &config.Config{Provider: "opencode"}
	german := providerNotReadyWarning(cfg)
	if !strings.HasPrefix(german, `Anbieter "opencode" ist nicht bereit. `) || strings.Contains(german, " is ") {
		t.Error(german)
	}
	if got := i18n.Whole(func(say func(string) string) string { return say("Reason: %s") + say("nobody translated this") }); got != "Reason: %snobody translated this" {
		t.Error(got)
	}
	i18n.Use("en")
	if english := providerNotReadyWarning(cfg); !strings.HasPrefix(english, `provider "opencode" is not ready. `) {
		t.Error(english)
	}
}
