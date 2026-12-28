package termsetup

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func env(home string, vars ...string) Env {
	m := map[string]string{}
	for i := 0; i < len(vars); i += 2 {
		m[vars[i]] = vars[i+1]
	}
	return Env{Get: func(k string) string { return m[k] }, GOOS: "linux", Home: home}
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil { // the file may be there already
		t.Fatal(err)
	}
}

func text(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

const bound = `[
  // mine
  { "key": "ctrl+k", "command": "x", "when": "a[0] // b" }, /* the
  end */
]
`

func TestVSCode(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".config", "Code", "User", "keybindings.json")
	e := env(home, "TERM_PROGRAM", "vscode")
	if said, ok := Run(e); !ok || !strings.HasPrefix(said, "Installed VSCode terminal Shift+Enter key binding") {
		t.Fatalf("a new file: %v %s", ok, said)
	}
	if got := text(t, path); got != "[\n  "+codeBlock+"\n]\n" {
		t.Errorf("a new file:\n%s", got)
	}
	was := text(t, path)
	if said, ok := Run(e); !ok || !strings.Contains(said, "already configured") || text(t, path) != was {
		t.Errorf("again: %v %s", ok, said)
	}

	put(t, path, bound)
	said, ok := Run(e)
	want := strings.Replace(bound, "end */\n]", "end */\n  "+codeBlock+"\n]", 1)
	if got := text(t, path); !ok || got != want {
		t.Errorf("comments and a trailing comma: %v %s\n%s", ok, said, got)
	}
	_, kept, _ := strings.Cut(said, "The file as it was: ")
	if text(t, kept) != bound {
		t.Error("no copy of what was there")
	}
	if fi, _ := os.Stat(path); runtime.GOOS != "windows" && fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", fi.Mode())
	}

	for in, out := range map[string]string{
		"":                                       "[\n  " + codeBlock + "\n]\n",
		"// only this\n":                         "// only this\n[\n  " + codeBlock + "\n]\n",
		"[]":                                     "[\n  " + codeBlock + "\n]",
		`[{"key":"a"}]`:                          "[{\"key\":\"a\"},\n  " + codeBlock + "\n]",
		"[{\"key\":\"a\"} // one, two\n]":        "[{\"key\":\"a\"}, // one, two\n  " + codeBlock + "\n]",
		`[{"key":"shift+enter","command":"-x"}]`: "[{\"key\":\"shift+enter\",\"command\":\"-x\"},\n  " + codeBlock + "\n]",
		`[{"key":"shift+enter","command":"x","when":"editorTextFocus"}]`: "[{\"key\":\"shift+enter\",\"command\":\"x\",\"when\":\"editorTextFocus\"},\n  " + codeBlock + "\n]",
	} {
		put(t, path, in)
		if said, ok := Run(e); !ok || text(t, path) != out {
			t.Errorf("%q: %v %s\n%s", in, ok, said, text(t, path))
		}
	}
	for _, in := range []string{`{"a":1}`, `[{"key":"a}]`, "[1]", `[{"key":"a"}] x`, "null"} {
		put(t, path, in)
		if said, ok := Run(e); ok || text(t, path) != in || !strings.Contains(said, "left unchanged") || !strings.Contains(said, codeBlock) {
			t.Errorf("%q: %v %s\n%s", in, ok, said, text(t, path))
		}
	}
	put(t, path, `[{"key":"Shift+Enter","command":"x","when":"terminalFocus"}]`)
	if said, _ := Run(e); !strings.Contains(said, "already configured") {
		t.Errorf("a binding of the person's own: %s", said)
	}
}

func TestOtherEditorsAndFar(t *testing.T) {
	home := t.TempDir()
	for dir, vars := range map[string][]string{
		"Cursor": {"CURSOR_TRACE_ID", "1"}, "VSCodium": {"VSCODE_GIT_ASKPASS_MAIN", "/usr/share/codium/x"},
		"Code - Insiders": {"VSCODE_GIT_ASKPASS_NODE", "/opt/Code - Insiders/code"}, "Windsurf": {"VSCODE_GIT_ASKPASS_MAIN", "/opt/Windsurf/x"},
	} {
		if said, ok := Run(env(home, append(vars, "TERM_PROGRAM", "vscode")...)); !ok {
			t.Error(said)
		}
		if _, err := os.Stat(filepath.Join(home, ".config", dir, "User", "keybindings.json")); err != nil {
			t.Error(err)
		}
	}
	far := t.TempDir()
	for _, vars := range [][]string{
		{"TERM_PROGRAM", "vscode", "SSH_CONNECTION", "1"}, {"TERM_PROGRAM", "vscode", "VSCODE_GIT_ASKPASS_MAIN", "/h/.vscode-server/x"},
		{"TERM_PROGRAM", "zed", "SSH_CONNECTION", "1"}, {"TERM", "alacritty", "SSH_TTY", "1"},
	} {
		if said, ok := Run(env(far, vars...)); ok || !strings.Contains(said, "another computer") {
			t.Errorf("%v: %v %s", vars, ok, said)
		}
	}
	if left, _ := os.ReadDir(far); len(left) > 0 {
		t.Errorf("written on the wrong computer: %v", left)
	}
}

func TestZed(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".config", "zed", "keymap.json")
	e := env(home, "TERM_PROGRAM", "zed")
	put(t, path, `[{"context":"Editor","bindings":{"shift-enter":"x"}},]`)
	if said, ok := Run(e); !ok || text(t, path) != "[{\"context\":\"Editor\",\"bindings\":{\"shift-enter\":\"x\"}},\n  "+zedBlock+"\n]" {
		t.Errorf("%v %s\n%s", ok, said, text(t, path))
	}
	if said, _ := Run(e); !strings.Contains(said, "already configured") {
		t.Error(said)
	}
	if runtime.GOOS == "windows" {
		return
	}
	real := filepath.Join(home, "dot", "keymap.json")
	put(t, real, "[]")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	if said, ok := Run(e); ok || !strings.Contains(said, "symbolic link") || text(t, real) != "[]" {
		t.Errorf("a link: %v %s", ok, said)
	}
}

func TestAlacritty(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".config", "alacritty", "alacritty.toml")
	e := env(home, "TERM", "alacritty")
	put(t, path, "[window]\nopacity = 1")
	if said, ok := Run(e); !ok || text(t, path) != "[window]\nopacity = 1\n\n"+alacritty {
		t.Errorf("%v %s\n%s", ok, said, text(t, path))
	}
	if said, _ := Run(e); !strings.Contains(said, "already configured") {
		t.Error(said)
	}
	for _, other := range []string{"[keyboard]\nbindings = []\n", "keyboard.bindings = []\n"} {
		put(t, path, other)
		if said, ok := Run(e); ok || text(t, path) != other || !strings.Contains(said, "another form") {
			t.Errorf("%v %s", ok, said)
		}
	}
}

func TestTerminalsWithNothingToInstall(t *testing.T) {
	home := t.TempDir()
	for want, vars := range map[string][]string{
		"works in Kitty": {"TERM", "xterm-kitty"}, "works in iTerm2": {"TERM_PROGRAM", "tmux", "LC_TERMINAL", "iTerm2", "TMUX", "x"},
		"extended-keys on": {"TERM_PROGRAM", "tmux", "TMUX", "x"}, "Option as Meta": {"TERM_PROGRAM", "Apple_Terminal"},
		"knows no setting": {"TERM", "xterm-256color"}, "1.25": {"WT_SESSION", "1"},
	} {
		if said, ok := Run(env(home, vars...)); !ok || !strings.Contains(said, want) {
			t.Errorf("%v: %s", vars, said)
		}
	}
	if left, _ := os.ReadDir(home); len(left) > 0 {
		t.Errorf("wrote %v", left)
	}
}
