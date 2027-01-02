package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
)

// pressed feeds msg and the messages of the folder listing it asks for.
func pressed(t *testing.T, m model, msg tea.Msg) model {
	t.Helper()
	next, cmd := m.Update(msg)
	m = next.(model)
	var follow func(tea.Cmd)
	follow = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch got := c().(type) {
		case tea.BatchMsg:
			for _, c := range got {
				follow(c)
			}
		case shellPathsMsg:
			next, _ := m.Update(got)
			m = next.(model)
		}
	}
	if m.shellAid.asked != "" {
		follow(cmd)
	}
	return m
}

func typeShell(t *testing.T, m model, text string) model {
	t.Helper()
	for _, r := range text {
		m = pressed(t, m, keyRunes(string(r)))
	}
	return m
}

var tabKey = tea.KeyMsg{Type: tea.KeyTab}

func TestShellTabCompletesEarlierLines(t *testing.T) {
	t.Parallel()
	m := newModel(plainOpts())
	m.width, m.height = 80, 24
	m.inputHistory = []string{"!go vet .", "!git log", "go on", "!go test ./x", "!git log", "!go vet .", "!go test ./x"}
	m = typeShell(t, m, "!go")
	for _, want := range []string{"go test ./x", "go vet .", "go vet ."} {
		if m = pressed(t, m, tabKey); m.input.Value() != want {
			t.Fatalf("Tab gave %q, want %q", m.input.Value(), want)
		}
	}
	// What is typed after it counts anew.
	m.input.SetValue("gi")
	if m = pressed(t, m, tabKey); m.input.Value() != "git log" || !m.shellMode {
		t.Fatalf("Tab gave %q", m.input.Value())
	}
	m.input.SetValue("nothing like it")
	if m = pressed(t, m, tabKey); m.input.Value() != "nothing like it" {
		t.Fatalf("Tab gave %q", m.input.Value())
	}
}

func TestShellPathList(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	for _, f := range []string{"src/main.go", "src/my file.go", "src/.hidden", "src/deep/x.go"} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := newModel(plainOpts())
	m.width, m.height = 80, 24
	m = typeShell(t, m, "!cat src")
	if m.shellAid.open() {
		t.Fatal("a list without a slash")
	}
	m = typeShell(t, m, "/")
	view := m.View()
	for _, want := range []string{"❯ src/deep/", "src/main.go", "src/my file.go"} {
		if !strings.Contains(view, want) {
			t.Fatalf("no %q in:\n%s", want, view)
		}
	}
	if strings.Contains(view, ".hidden") {
		t.Fatalf("a hidden file is listed:\n%s", view)
	}
	// Into the folder, and the file in it.
	if m = pressed(t, m, tabKey); m.input.Value() != "cat src/deep/" || !strings.Contains(m.View(), "src/deep/x.go") {
		t.Fatalf("%q\n%s", m.input.Value(), m.View())
	}
	if m = pressed(t, m, tabKey); m.input.Value() != "cat src/deep/x.go " || m.shellAid.open() {
		t.Fatalf("%q", m.input.Value())
	}
	// The arrows choose; a space in a name is escaped, or stays in quotes.
	for typed, want := range map[string]string{"cat src/m": `cat src/my\ file.go `, `cat "src/m`: `cat "src/my file.go" `, "cat <./src/m": `cat <./src/my\ file.go `} {
		m.input.SetValue("")
		m = typeShell(t, m, typed)
		m = pressed(t, m, tea.KeyMsg{Type: tea.KeyDown})
		if m = pressed(t, m, tabKey); m.input.Value() != want {
			t.Errorf("%q became %q, want %q", typed, m.input.Value(), want)
		}
	}
	// Esc closes the list and nothing else; Enter runs the line as it is.
	m.input.SetValue("")
	m = typeShell(t, m, "ls ./src/")
	if m = pressed(t, m, tea.KeyMsg{Type: tea.KeyEsc}); m.shellAid.open() || m.input.Value() != "ls ./src/" || !m.shellMode {
		t.Fatalf("esc: open %v, %q", m.shellAid.open(), m.input.Value())
	}
	m = typeShell(t, m, "m")
	if !m.shellAid.open() {
		t.Fatal("no list again")
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m = next.(model); !m.shellRunning || m.shellAid.open() {
		t.Fatal("Enter did not run the line")
	}
	m.interruptShell("esc")
}

func TestLastTypedWord(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]typedWord{
		"ls ~/a":       {start: 3, text: "~/a", home: true},
		`ls '~/a b`:    {start: 3, text: "~/a b", quote: '\''},
		`ls a\ b/c`:    {start: 3, text: "a b/c"},
		`x="a b"/c`:    {start: 2, text: "a b/c"},
		"a|b;./c":      {start: 4, text: "./c"},
		`cat "a\"b\c/`: {start: 4, text: `a"b\c/`, quote: '"'},
		"ls ":          {start: 3},
	} {
		if got := lastTypedWord(line); got != want {
			t.Errorf("%q: %+v, want %+v", line, got, want)
		}
	}
}

// respondToBashCommands false: no turn starts; the next prompt brings what ran.
func TestShellOutputWaitsForThePrompt(t *testing.T) {
	t.Parallel()
	o, off := plainOpts(), false
	o.Screen = &config.Settings{RespondToBashCommands: &off}
	m := newModel(o)
	m.width, m.height = 80, 24
	for _, c := range []string{"one", "two"} {
		m.shellRunning = true
		next, _ := m.Update(shellDoneMsg{command: c, stdout: "out " + c})
		if m = next.(model); m.running {
			t.Fatal("a turn started")
		}
	}
	sent := func() (out []string) {
		md := map[string]string{}
		m.shellAid.send(md)
		if raw := md[core.MetaShellOutput]; raw != "" {
			if err := json.Unmarshal([]byte(raw), &out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	got := sent()
	if len(got) != 2 || !strings.Contains(got[0], "<bash-stdout>out one<") || !strings.Contains(got[1], "<bash-input>two<") {
		t.Fatalf("%q", got)
	}
	if again := sent(); len(again) != 2 {
		t.Fatal("a turn that did not start took them")
	}
	next, _ := m.Update(turnStartedMsg{taskID: "tsk_1"})
	if m = next.(model); len(sent()) != 0 {
		t.Fatal("they are sent twice")
	}
	m.shellAid.hold(shellDoneMsg{command: "x"})
	m.leaveConversation()
	if len(sent()) != 0 {
		t.Fatal("another conversation gets them")
	}
	if l := m.shellAid.left; len(l) != 1 || len(l[0].ran) != 1 {
		t.Fatalf("%v is left for its own", l)
	}
}

func TestHeldShellOutputIsBounded(t *testing.T) {
	t.Parallel()
	a := &shellAid{}
	for range 30 {
		a.hold(shellDoneMsg{command: "c", stdout: strings.Repeat("x", shellContextBytes)})
	}
	md := map[string]string{}
	a.send(md)
	if n := len(md[core.MetaShellOutput]); n > heldShellBytes+20<<10 {
		t.Fatalf("%d bytes", n)
	}
	if last := a.held[29].stdout; len(last) != shellContextBytes || !strings.Contains(a.held[0].stdout, "left out") {
		t.Fatal("the newest go first")
	}
}
