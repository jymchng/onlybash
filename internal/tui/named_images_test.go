package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// S73-3: a path as a person types it and as terminals write a dropped file.
func TestFindPaths(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	type tc struct {
		text string
		want []string
		only bool
	}
	cases := []tc{
		{text: "it's /not one", want: []string{"/not"}},
		{text: "see shot.png and ./a/b.png"},
		{text: ""},
	}
	if runtime.GOOS == "windows" {
		cases = []tc{
			{text: `what is wrong in C:\Users\me\shot.png?`, want: []string{`C:\Users\me\shot.png`}},
			{text: `"C:\Users\me\my shot.png"`, want: []string{`C:\Users\me\my shot.png`}, only: true},
			{text: "file:///C:/a%20b.png", want: []string{`C:\a b.png`}, only: true},
		}
	} else {
		cases = append(cases, []tc{
			{text: "what is wrong in /tmp/shot.png?", want: []string{"/tmp/shot.png"}},
			{text: "(/tmp/a.png), then `/tmp/b.png`.", want: []string{"/tmp/a.png", "/tmp/b.png"}},
			{text: `/tmp/my\ shot\ \(1\).png `, want: []string{"/tmp/my shot (1).png"}, only: true},
			{text: `'/tmp/my shot.png' "/tmp/b c.png"`, want: []string{"/tmp/my shot.png", "/tmp/b c.png"}, only: true},
			{text: `'/tmp/it'\''s.png'`, want: []string{"/tmp/it's.png"}, only: true},
			{text: "/tmp/10.00\\ \u202fAM.png", want: []string{"/tmp/10.00 \u202fAM.png"}, only: true},
			{text: "file:///tmp/a%20b.png", want: []string{"/tmp/a b.png"}, only: true},
			{text: "why is @~/shot.png grey", want: []string{filepath.Join(home, "shot.png")}},
			{text: "/tmp/x/../a.png", want: []string{"/tmp/a.png"}, only: true},
		}...)
	}
	for _, c := range cases {
		paths, only := findPaths(c.text)
		var got []string
		for _, p := range paths {
			got = append(got, p.path)
		}
		if !slices.Equal(got, c.want) || only != c.only {
			t.Errorf("%q: %q (only %v), want %q (only %v)", c.text, got, only, c.want, c.only)
		}
	}
}

// Only what the person typed or dropped in the prompt is named: not what a
// pasted text, a command's output or a restored prompt says.
func TestOnlyTypedPathsAreNamed(t *testing.T) {
	var mu sync.Mutex
	sent := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in client.TaskSubmit
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/tasks") && json.NewDecoder(r.Body).Decode(&in) == nil {
			mu.Lock()
			sent[in.Input] = in.Metadata[core.MetaNamedFiles]
			mu.Unlock()
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"task_id":"t_1"}`))
	}))
	defer srv.Close()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	typed := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }
	paste := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true} }
	burst := func(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Alt: true} }
	long := strings.Repeat("log line\n", 10) + "see " + a + "\n"

	for _, c := range []struct {
		name  string
		input []tea.KeyMsg
		want  string
	}{
		{"typed", []tea.KeyMsg{typed("look at " + a)}, a},
		{"dropped", []tea.KeyMsg{typed("look at "), paste("'" + a + "'")}, a},
		{"in a pasted line", []tea.KeyMsg{typed("why? "), paste("open " + a + " now")}, ""},
		{"in a pasted line, a bracket typed before it", []tea.KeyMsg{typed("("), paste("'" + a + "' is open")}, ""},
		{"in a long paste", []tea.KeyMsg{typed("why? "), paste(long)}, ""},
		{"in a long paste, expanded", []tea.KeyMsg{paste(long), paste(long)}, ""},
		{"typed beside a paste", []tea.KeyMsg{paste("open " + a + " now"), typed(" and " + b)}, b},
		{"pasted in a text, then dropped", []tea.KeyMsg{paste("open " + a + " now "), paste(a)}, a},
		{"pasted as single keys", []tea.KeyMsg{typed("see "), burst("open " + a + " now")}, ""},
		{"dropped as single keys", []tea.KeyMsg{typed("see "), burst(a)}, a},
	} {
		t.Run(c.name, func(t *testing.T) {
			o := plainOpts()
			o.Client, o.AgentID = client.New(srv.URL), "agt_1"
			m := newModel(o)
			m.width, m.height = 200, 40
			for _, k := range c.input {
				if k.Paste {
					m = update(t, m, k)
					continue
				}
				for i, r := range k.Runes {
					m.lastKey = time.Time{}
					if k.Alt && i > 0 { // Alt marks a burst here: no pause between its keys
						m.lastKey = time.Now().Add(time.Hour)
					}
					key := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
					if r == ' ' {
						key.Type = tea.KeySpace
					}
					m = update(t, m, key)
				}
			}
			text := m.expandPastes(m.composedInput())
			if got := m.namedFiles(text); got != c.want {
				t.Errorf("%q names %q, want %q", text, got, c.want)
			}
		})
	}

	// ctrl+v reads the clipboard itself: no paste reaches the program.
	defer func(f func() (string, error)) { readClipboard = f }(readClipboard)
	for _, c := range []struct{ text, want string }{{"open " + a + " now", ""}, {a, a}} {
		readClipboard = func() (string, error) { return c.text, nil }
		m := newModel(plainOpts())
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
		m = update(t, next.(model), answerOf(cmd))
		if got := m.namedFiles(m.composedInput()); m.composedInput() != c.text || got != c.want {
			t.Errorf("ctrl+v: %q names %q, want %q", m.composedInput(), got, c.want)
		}
	}

	o := plainOpts()
	o.Client, o.AgentID, o.InitialPrompt = client.New(srv.URL), "agt_1", "look at "+a
	m := newModel(o)
	for name, c := range map[string]struct {
		cmd         tea.Cmd
		input, want string
	}{
		"typed":               {m.submitTyped("see " + b), "see " + b, b},
		"made by this client": {m.submit("go on with " + b), "go on with " + b, ""},
		"a command's output":  {m.submit(shellTurnInput(shellDoneMsg{command: "ls", stdout: b})), shellTurnInput(shellDoneMsg{command: "ls", stdout: b}), ""},
		"the launch argument": {m.submitTyped("look at " + a), "look at " + a, ""},
	} {
		c.cmd()
		if got, ok := sent[c.input]; !ok || got != c.want {
			t.Errorf("%s: sent %v with %q, want %q", name, ok, got, c.want)
		}
	}
}
