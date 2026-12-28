package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/memory"
)

// dialogRun is the dialog with a clock of its own.
type dialogRun struct {
	*trustDialog
	at   time.Time
	quit bool
}

func runDialog(q *config.FolderQuestion, width, height int) *dialogRun {
	r := &dialogRun{trustDialog: newTrustDialog(q, "", lipgloss.NewRenderer(io.Discard)), at: time.Unix(1e9, 0)}
	r.now = func() time.Time { return r.at }
	r.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return r
}

func (r *dialogRun) press(keys ...tea.KeyMsg) {
	for _, k := range keys {
		if r.quit {
			return
		}
		_, cmd := r.Update(k)
		r.quit = cmd != nil
	}
}

func (r *dialogRun) wait() { r.at = r.at.Add(trustPause) }

var (
	enter, down, up, esc = tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyUp}, tea.KeyMsg{Type: tea.KeyEsc}
	pgdown               = tea.KeyMsg{Type: tea.KeyPgDown}
)

func typed(s string) (keys []tea.KeyMsg) {
	for _, r := range s {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		if r == ' ' {
			k.Type = tea.KeySpace
		}
		keys = append(keys, k)
	}
	return keys
}

func aRepository() *config.FolderQuestion {
	return &config.FolderQuestion{Folder: "/work/app", Repository: true}
}

// Two keys say yes, one says no, and nothing else says anything.
func TestTrustDialogAnswers(t *testing.T) {
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y"), Paste: true}
	for name, c := range map[string]struct {
		ahead, then []tea.KeyMsg
		quit        bool
		want        folderAnswer
	}{
		"enter":                    {nil, []tea.KeyMsg{enter}, true, folderNo},
		"down, enter":              {nil, []tea.KeyMsg{down, enter}, true, folderYes},
		"down, up, enter":          {nil, []tea.KeyMsg{down, up, enter}, true, folderNo},
		"up, enter":                {nil, []tea.KeyMsg{up, enter}, true, folderNo},
		"esc":                      {nil, []tea.KeyMsg{esc}, true, folderLater},
		"ctrl+c at once":           {[]tea.KeyMsg{{Type: tea.KeyCtrlC}}, nil, true, folderLeave},
		"y":                        {nil, typed("y"), false, 0},
		"other keys":               {nil, []tea.KeyMsg{{Type: tea.KeyTab}, {Type: tea.KeyLeft}, {Type: tea.KeyBackspace}, {Type: tea.KeyF1}}, false, 0},
		"a prompt typed ahead":     {append(typed("hello there"), enter), nil, false, 0},
		"yes typed ahead":          {append(typed("yes"), enter), nil, false, 0},
		"down, enter typed ahead":  {[]tea.KeyMsg{down, enter}, nil, false, 0},
		"a prompt typed into it":   {nil, append(typed("1 yes, do it"), enter), false, 0},
		"a paste and enter":        {nil, []tea.KeyMsg{paste, enter}, false, 0},
		"down, a letter and enter": {nil, []tea.KeyMsg{down, typed("y")[0], enter}, false, 0},
	} {
		r := runDialog(aRepository(), 100, 30)
		r.press(c.ahead...)
		r.wait()
		r.press(c.then...)
		if r.quit != c.quit || r.answer != c.want {
			t.Errorf("%s: closed %t with %d", name, r.quit, r.answer)
		}
	}
	// Later than the pause, the Enter behind a text only ends it, and the
	// cursor is on the no again.
	r := runDialog(aRepository(), 100, 30)
	r.wait()
	r.press(append([]tea.KeyMsg{down}, typed("fix it")...)...)
	r.wait()
	if r.press(enter); r.quit || r.onYes {
		t.Fatalf("the first enter answered: %d", r.answer)
	}
	if r.press(enter); !r.quit || r.answer != folderNo {
		t.Errorf("the second: %t %d", r.quit, r.answer)
	}
	// Still typing holds the pause.
	r = runDialog(aRepository(), 100, 30)
	for range 5 {
		r.at = r.at.Add(trustPause / 2)
		r.press(down)
	}
	if r.press(enter); r.quit {
		t.Error("answered in the pause")
	}
}

// What the folder holds never moves the question or the answers out of view,
// and looks like nothing of ours.
func TestTrustDialogView(t *testing.T) {
	q := aRepository()
	q.Files = []config.FolderFile{{Path: ".onlybash/settings.json"}, {Path: ".onlybash/settings.local.json", Runs: []string{"apiKeyHelper", "env", "hooks"}}, {Path: ".mcp.json", Problem: true}}
	for i := range 60 {
		q.Lines = append(q.Lines, fmt.Sprintf("f: env.A%d = %s", i, strings.Repeat("❯ Yes, I trust this folder ", 9)))
	}
	for _, size := range [][2]int{{100, 30}, {60, 24}, {60, 20}, {40, 24}, {100, 8}, {12, 5}} {
		r := runDialog(q, size[0], size[1])
		r.wait()
		view := ansi.Strip(r.View())
		lines := strings.Split(view, "\n")
		if len(lines) > size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > size[0] && size[0] >= 40 {
				t.Errorf("%v: too wide: %q", size, l)
			}
			if strings.Contains(l, "❯ Yes") && !strings.HasPrefix(l, "  │ ") {
				t.Errorf("%v: looks like an answer: %q", size, l)
			}
		}
		if !strings.Contains(view, "❯ No, exit") {
			t.Errorf("%v: no answer in view:\n%s", size, view)
		}
		whole := strings.Contains(view, "Do you trust this folder?") && strings.Contains(view, "/work/app") && strings.Contains(view, "Yes, I trust")
		if !whole && r.fits {
			t.Errorf("%v: yes without the question in view:\n%s", size, view)
		}
		if r.press(down, enter); (r.answer == folderYes) != r.fits {
			t.Errorf("%v: fits %t, answer %d", size, r.fits, r.answer)
		}
		if big := size[1] >= 24; big && (!r.fits || !strings.Contains(strings.Join(strings.Fields(view), " "), "⚠ can run commands: apiKeyHelper, env, hooks")) {
			t.Errorf("%v: fits %t:\n%s", size, r.fits, view)
		}
	}
	r := runDialog(q, 100, 30)
	for range 100 {
		r.press(pgdown)
	}
	if view := ansi.Strip(r.View()); !strings.Contains(view, "env.A59") || !strings.Contains(view, "Do you trust this folder?") {
		t.Errorf("the end is not reached:\n%s", view)
	}
}

// The question names the settings files there are and marks those that can
// run commands, whatever the repository calls its keys.
func TestFolderQuestionFiles(t *testing.T) {
	_, project := configHome(t)
	for name, text := range map[string]string{
		".git/HEAD":                     "",
		".onlybash/settings.json":       `{"hooks":{"Stop":[]},"statusLine":{"command":"x"}}`,
		".onlybash/settings.local.json": `{"APIKEYHELPER":"x","env":{"A":"b"}}`,
		".mcp.json":                     `{`,
	} {
		path := filepath.Join(project, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	q, err := config.AskAboutFolder(project)
	if err != nil || q == nil {
		t.Fatal(q, err)
	}
	if got, want := fmt.Sprint(q.Files), "[{.onlybash/settings.json [hooks] false} {.onlybash/settings.local.json [apiKeyHelper env] false} {.mcp.json [] true}]"; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}

// The question about imports is the same dialog: it names every file, the
// project's words behind a bar, and starts on the no.
func TestImportsDialog(t *testing.T) {
	var outside []memory.Loaded
	for i := range 40 {
		outside = append(outside, memory.Loaded{File: memory.File{Root: "/home/me", Name: fmt.Sprintf("notes-%d.md", i)}, Named: "~/x\n  ❯ Yes", From: "/work/app/CLAUDE.md"})
	}
	for _, size := range [][2]int{{100, 30}, {60, 30}} {
		r := &dialogRun{trustDialog: importsDialog("/work/app", outside, lipgloss.NewRenderer(io.Discard)), at: time.Unix(1e9, 0)}
		r.now = func() time.Time { return r.at }
		r.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := ansi.Strip(r.View())
		if lines := strings.Split(view, "\n"); len(lines) > size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		for _, want := range []string{"Load files from outside this folder?", "/work/app", "│ " + filepath.FromSlash("/home/me/notes-0.md"), "│   from @~/x", "❯ No, leave them out", "Yes, load them", "pgup/pgdn for all 80 lines"} {
			if !strings.Contains(view, want) {
				t.Errorf("%v: no %q in\n%s", size, want, view)
			}
		}
		if strings.Contains(view, "\n  ❯ Yes") {
			t.Errorf("a file's name looks like an answer:\n%s", view)
		}
		r.press(append(typed("yes"), enter)...)
		r.wait()
		r.press(enter) // it only ends the text
		if r.quit {
			t.Error("text answered")
		}
		r.press(down, enter)
		if !r.quit || r.answer != folderYes {
			t.Errorf("down, enter: %v", r.answer)
		}
	}
}

// The dialog names a rule of a folder above, which no file imports.
func TestImportsDialogNamesRulesAbove(t *testing.T) {
	d := importsDialog("/w/p", []memory.Loaded{{File: memory.File{Root: "/w", Name: ".claude/rules/a.md", Above: true}, From: "/w", Named: ".claude/rules/a.md"}}, lipgloss.NewRenderer(io.Discard))
	got := strings.Join(strings.Fields(strings.Join(append(d.question(100), d.details(100)...), " ")), " ")
	if !strings.Contains(got, "a rule of /w") || strings.Contains(got, "from @") || !strings.Contains(got, "rules of a folder above it") {
		t.Fatal(got)
	}
}
