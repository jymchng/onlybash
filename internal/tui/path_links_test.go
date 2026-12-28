package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestPathRef(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"internal/tui/app.go":         "internal/tui/app.go",
		"app.go:12, and":              "app.go:12",
		"app.go:12-20.":               "app.go:12-20",
		"app.go:12:5":                 "app.go:12:5",
		"docs/a.md#L7-L9)":            "docs/a.md#L7-L9",
		"docs/a.md#heading":           "docs/a.md",
		"./run.sh.":                   "./run.sh",
		"/etc/hosts":                  "/etc/hosts",
		"a_b/c_d.go":                  "a_b/c_d.go",
		"word":                        "",
		"end.":                        "",
		"dir/":                        "",
		"https://example.com/a.go":    "",
		"//server/share/a.go":         "",
		"internal/*.go":               "",
		`C:\Users\a.go`:               "",
		"${HOME}/a":                   "",
		"--flag":                      "",
		"...":                         "",
		"app.go:12abc":                "app.go",
		strings.Repeat("a", 5) + "/b": "aaaaa/b",
	} {
		if got := text[:pathRef(text, 0, false)]; got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	for text, want := range map[string]string{"Makefile": "Makefile", "app/[id]/page.tsx": "app/[id]/page.tsx", "日本/a.txt:3": "日本/a.txt:3", "http://x/y": ""} {
		if got := text[:pathRef(text, 0, true)]; got != want {
			t.Errorf("code %q: %q, want %q", text, got, want)
		}
	}
	for ref, want := range map[string]string{"a.go": "a.go 0", "a.go:12": "a.go 12", "a.go:12-20": "a.go 12", "a.go:12:5": "a.go 12", "a.go#L7-L9": "a.go 7"} {
		if name, line := pathParts(ref); fmt.Sprint(name, " ", line) != want {
			t.Errorf("%q: %s %d", ref, name, line)
		}
	}
}

// aProject is a repository with a few files, and one outside it.
func aProject(t *testing.T) (root string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "proj")
	var long strings.Builder
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&long, "\tline%d := %d\n", i, i)
	}
	for name, text := range map[string]string{
		".git/HEAD":            "ref: refs/heads/main\n",
		"internal/long_one.go": long.String(),
		"Makefile":             "all:\n",
		"evil.txt":             "a\x1b]0;title\x07b\x1b[2Jc\u202e\r\nsecond\n",
		"picture.bin":          "\x00\x01",
		"empty.txt":            "",
		"sub/here.txt":         "here\n",
		"../outside.txt":       "secret\n",
	} {
		file := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// aReader is a mouser in a project, in a window of 120 columns.
func aReader(t *testing.T, window int, answer string) *mouser {
	t.Helper()
	root := aProject(t)
	o := styledOpts()
	u := newMouser(t, window, RenderAssistant(&o, answer, flowWidth))
	u.m.styles, u.m.plain = newStyles(false), false
	u.m.opts.Workspace = root
	u.send(tea.WindowSizeMsg{Width: window, Height: 30})
	return u
}

// follow clicks a text and hands on what is read.
func (u *mouser) follow(text string, by int) {
	u.Helper()
	x, y := u.at(text)
	u.mouse(tea.MouseActionPress, x+by, y)
	next, cmd := u.m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonLeft, X: x + by, Y: y})
	u.m = next.(model)
	u.run(cmd)
}

func (u *mouser) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			u.run(c)
		}
	default:
		u.send(msg)
	}
}

func TestPathsAreLinks(t *testing.T) {
	const answer = "See `internal/long_one.go:120`, sub/here.txt and `Makefile`. Not `internal/none.go`, ../outside.txt or `sub`.\n\n```\nMakefile\n```\n"
	underlined := func(u *mouser) (out []string) {
		for _, p := range strings.Split(u.m.View(), "\x1b[4m")[1:] {
			text, _, _ := strings.Cut(p, "\x1b[24m")
			out = append(out, stripANSI(text))
		}
		return out
	}
	u := aReader(t, 120, answer)
	if got, want := strings.Join(underlined(u), "|"), "internal/long_one.go:120|sub/here.txt|Makefile"; got != want {
		t.Errorf("underlined: %q, want %q", got, want)
	}
	if strings.Contains(u.m.View(), "\x1b]8;;file") {
		t.Error("an address for another program")
	}
	// Too narrow for the panel, or the files are on another machine.
	u.send(tea.WindowSizeMsg{Width: 109, Height: 30})
	if got := underlined(u); got != nil {
		t.Errorf("at 109 columns: %q", got)
	}
	u.follow("internal/long_one", 2)
	if u.m.side.file != nil {
		t.Error("opened at 109 columns")
	}
	u.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	u.m.opts.RemoteServer = true
	if got := underlined(u); got != nil {
		t.Errorf("with a server elsewhere: %q", got)
	}
}

func TestFileInProject(t *testing.T) {
	root := aProject(t)
	if err := os.Symlink(filepath.Join(root, "..", "outside.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Skip(err)
	}
	for name, want := range map[string]bool{
		"sub/here.txt": true, filepath.ToSlash(filepath.Join(root, "Makefile")): true, "./Makefile": true, "sub/../Makefile": true,
		"link.txt": false, "../outside.txt": false, "/etc/passwd": false, "sub": false, "//host/share": false, `\\host\share`: false, "": false,
	} {
		if got := fileInProject(root, name) != ""; got != want {
			t.Errorf("%q: %v", name, got)
		}
	}
	if fileInProject(filepath.Join(root, "sub"), "here.txt") == "" || fileInProject(filepath.Join(root, "sub"), "Makefile") == "" {
		t.Error("from a folder of the repository")
	}
}

func TestOpenAPath(t *testing.T) {
	u := aReader(t, 120, "See `internal/long_one.go:120` for it, or `evil.txt`, `picture.bin`, `empty.txt`.")
	width := u.m.width
	u.follow("internal/long_one", 3)
	v := stripANSI(u.m.View())
	if u.m.width >= width || !strings.Contains(v, "│ internal/long_one.go:120") || !strings.Contains(v, "❯ 120     line120 := 120") {
		t.Fatalf("not open at its line:\n%s", v)
	}

	// Keys scroll it, others are the prompt's, Esc closes it.
	top := u.m.side.file.at
	u.key(kDown)
	if u.m.side.file.at != top+1 {
		t.Error("↓")
	}
	u.key(tea.KeyMsg{Type: tea.KeyHome})
	if v := stripANSI(u.m.View()); !strings.Contains(v, "line1 := 1") {
		t.Errorf("Home:\n%s", v)
	}
	u.key(tea.KeyMsg{Type: tea.KeyEnd})
	if v := stripANSI(u.m.View()); !strings.Contains(v, "line200 := 200") {
		t.Errorf("End:\n%s", v)
	}
	u.typed("x")
	if u.m.input.Value() != "x" || u.m.side.file.focus {
		t.Error("a letter does not go to the prompt")
	}
	at := u.m.side.file.at
	u.key(tea.KeyMsg{Type: tea.KeyCtrlUp})
	if u.m.side.file.at != at-1 {
		t.Error("Ctrl+↑ without the focus")
	}
	x := u.m.width + 5
	u.click(x, 10)
	u.key(kEsc)
	if u.m.side.file != nil || u.m.width != width || u.m.input.Value() != "x" {
		t.Errorf("Esc: file %v, width %d, prompt %q", u.m.side.file != nil, u.m.width, u.m.input.Value())
	}

	// Control characters are shown, not sent.
	u.follow("evil.txt", 1)
	raw := u.m.View()
	if strings.Contains(raw, "\x1b]0;") || strings.Contains(raw, "\x1b[2J") || strings.Contains(raw, "\u202e") || strings.Contains(raw, "\r") ||
		!strings.Contains(stripANSI(raw), `a\u001b]0;title\u0007b\u001b[2Jc\u202e`) {
		t.Errorf("control characters:\n%q", raw)
	}
	u.follow("picture.bin", 1)
	if !strings.Contains(u.m.View(), "holds no text") {
		t.Error("a file that is no text")
	}
	u.follow("empty.txt", 1)
	if !strings.Contains(u.m.View(), "The file is empty") {
		t.Error("an empty file")
	}
	u.click(u.m.side.window-1, 0)
	if u.m.side.file != nil {
		t.Error("✕ does not close it")
	}
}

// Ctrl+X F opens without a mouse what is on the screen, the last one first.
func TestOpenAPathWithKeys(t *testing.T) {
	u := aReader(t, 120, "See `internal/long_one.go:7` and `sub/here.txt`, not `none.go`.")
	next := func(want string) {
		t.Helper()
		u.key(tea.KeyMsg{Type: tea.KeyCtrlX})
		m, cmd := u.m.Update(keyRunes("f"))
		u.m = m.(model)
		u.run(cmd)
		if v := u.m.side.file; v == nil || v.name != want || v.loading {
			t.Errorf("not %s: %+v", want, v)
		}
	}
	next("sub/here.txt")
	next("internal/long_one.go")
	next("sub/here.txt")
	if u.m.input.Value() != "" {
		t.Errorf("the prompt has %q", u.m.input.Value())
	}
	u.key(kEsc)
	if u.m.side.file != nil {
		t.Error("Esc")
	}
	u.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	u.key(tea.KeyMsg{Type: tea.KeyCtrlX}, keyRunes("f"))
	if u.m.side.file != nil || u.m.input.Value() != "" {
		t.Error("at 100 columns")
	}
}

// The file takes the place of /diff's panel and gives it back.
func TestFileOverTheChanges(t *testing.T) {
	u := aReader(t, 120, "See `sub/here.txt`.")
	u.m.side.d = &diffPanel{turn: -1}
	u.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	width := u.m.width
	u.follow("sub/here", 1)
	if v := stripANSI(u.m.View()); u.m.width != width || !strings.Contains(v, "1 here") {
		t.Fatalf("no file:\n%s", v)
	}
	u.key(kEsc)
	if u.m.side.file != nil || u.m.side.d == nil || !u.m.sideShown() || u.m.width != width {
		t.Error("the changes are not back")
	}
	u.click(0, 0) // or it is a double click
	u.follow("sub/here", 1)
	u.m.toggleSide()
	if u.m.side.file != nil || u.m.side.d == nil {
		t.Error("/diff does not lead back to the changes")
	}
	// Hidden in a narrow window, it takes no keys.
	u.click(0, 0)
	u.follow("sub/here", 1)
	u.send(tea.WindowSizeMsg{Width: 80, Height: 30})
	u.typed("a")
	if u.m.sideShown() || u.m.input.Value() != "a" {
		t.Error("hidden, but it takes keys")
	}
}

// Of a long file only what is seen is laid out, and rows of a line that is
// higher than the window can all be reached.
func TestLongFiles(t *testing.T) {
	u := aReader(t, 120, "x")
	u.m.openFile("long.go", "long.go", 0)
	v := u.m.side.file
	v.loading = false
	for i := range 50_000 {
		v.f.lines = append(v.f.lines, fmt.Sprintf(" \tx%d := call(%d)", i, i))
	}
	start := time.Now()
	u.key(tea.KeyMsg{Type: tea.KeyEnd})
	if out := stripANSI(u.m.View()); !strings.Contains(out, "50000     x49999 := call(49999)") {
		t.Errorf("End:\n%s", out)
	}
	if took := time.Since(start); took > time.Second {
		t.Errorf("it took %v", took)
	}
	u.key(kDown)
	if at, _ := u.m.fileEnd(); v.at != at {
		t.Errorf("behind the end: %d, not %d", v.at, at)
	}

	v.f.lines = []string{" " + strings.Repeat("0123456789 ", 300) + "last"}
	v.at, v.sub = 0, 0
	seen := false
	for range 200 {
		seen = seen || strings.Contains(stripANSI(u.m.View()), "last")
		u.key(kDown)
	}
	if !seen {
		t.Error("the end of a long line cannot be reached")
	}
	for range 200 {
		u.key(tea.KeyMsg{Type: tea.KeyUp})
	}
	if v.at != 0 || v.sub != 0 {
		t.Errorf("back at the top: %d, %d", v.at, v.sub)
	}
}
