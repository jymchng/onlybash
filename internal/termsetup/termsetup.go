// Package termsetup is /terminal-setup: it gives terminals that send Enter for
// Shift+Enter a binding that breaks the line in OnlyBash's prompt, as Claude
// Code's command does, and says of the others what they need.
package termsetup

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Env is where the program runs; tests make one up.
type Env struct {
	Get  func(string) string
	GOOS string
	Home string
}

// What the bindings send: Escape and Enter, which is Alt+Enter.
const (
	codeBlock = `{ "key": "shift+enter", "command": "workbench.action.terminal.sendSequence", "when": "terminalFocus", "args": { "text": "\u001b\r" } }`
	zedBlock  = `{ "context": "Terminal", "bindings": { "shift-enter": ["terminal::SendText", "\u001b\r"] } }`
	alacritty = "[[keyboard.bindings]]\nkey = \"Return\"\nmods = \"Shift\"\nchars = \"\\u001B\\r\"\n"
)

// Everywhere is what works in every terminal.
const Everywhere = "Ctrl+J, or \\ and then Enter, breaks the line in every terminal."

const tmuxLines = `
  set -s extended-keys on
  set -as terminal-features 'xterm*:extkeys'
  set -g focus-events on
  set -g allow-passthrough on`

// Run sets up the terminal that it runs in. ok is false when it was to change
// something and did not.
func Run(e Env) (text string, ok bool) {
	program := e.Get("TERM_PROGRAM")
	switch {
	case program == "iTerm.app" || e.Get("LC_TERMINAL") == "iTerm2":
		return native("iTerm2", e) + "\nFor /copy, turn on Settings → General → Selection → \"Applications in terminal may access clipboard\".", true
	case e.Get("TMUX") != "":
		return "In tmux, Shift+Enter needs these lines in ~/.tmux.conf:\n" + tmuxLines +
			"\n\nThen run tmux source-file ~/.tmux.conf, detach, attach again and start OnlyBash again. If your terminal is VS Code, Cursor, Alacritty or Zed, run /terminal-setup in it outside of tmux too.\n" + Everywhere, true
	case e.Get("STY") != "":
		return "GNU screen passes no Shift+Enter on. " + Everywhere, true
	case program == "vscode":
		return code(e)
	case program == "zed" || e.Get("ZED_TERM") == "true":
		return zed(e)
	case e.Get("ALACRITTY_WINDOW_ID") != "" || strings.HasPrefix(e.Get("TERM"), "alacritty"):
		return alacrittySetup(e)
	case program == "ghostty" || e.Get("TERM") == "xterm-ghostty":
		return native("Ghostty", e), true
	case program == "WezTerm":
		return native("WezTerm", e), true
	case program == "WarpTerminal":
		return native("Warp", e), true
	case e.Get("KITTY_WINDOW_ID") != "" || e.Get("TERM") == "xterm-kitty":
		return native("Kitty", e), true
	case strings.HasPrefix(e.Get("TERM"), "foot"):
		return native("foot", e), true
	case program == "Apple_Terminal":
		return "Turn on Settings → Profiles → Keyboard → \"Use Option as Meta Key\": then Option+Enter breaks the line, and the other Option shortcuts work.\n" + Everywhere, true
	case e.Get("WT_SESSION") != "" && e.GOOS != "windows":
		return "Windows Terminal sends Shift+Enter from version 1.25 on; there is nothing to set up.\n" + Everywhere, true
	}
	return "OnlyBash knows no setting for Shift+Enter in this terminal. If it speaks the kitty keyboard protocol, Shift+Enter works already.\n" + Everywhere, true
}

func native(name string, e Env) string {
	if e.GOOS == "windows" {
		return Everywhere
	}
	return "Shift+Enter works in " + name + " without a setup."
}

// far reports a program on another computer than the terminal's window: the
// file to change is not here.
func far(e Env) bool { return e.Get("SSH_CONNECTION") != "" || e.Get("SSH_TTY") != "" }

// code is VS Code and the editors made from it.
func code(e Env) (string, bool) {
	from := strings.ToLower(e.Get("VSCODE_GIT_ASKPASS_MAIN") + " " + e.Get("VSCODE_GIT_ASKPASS_NODE") + " " + e.Get("__CFBundleIdentifier"))
	name, dir := "VSCode", "Code"
	switch {
	case e.Get("CURSOR_TRACE_ID") != "" || strings.Contains(from, "cursor"):
		name, dir = "Cursor", "Cursor"
	case strings.Contains(from, "windsurf"):
		name, dir = "Devin Desktop", "Windsurf"
	case strings.Contains(from, "codium"):
		name, dir = "VSCodium", "VSCodium"
	case strings.Contains(from, "insiders"):
		name, dir = "VSCode Insiders", "Code - Insiders"
	}
	path := filepath.Join(configDir(e), dir, "User", "keybindings.json")
	hand := "To add it yourself, open \"Preferences: Open Keyboard Shortcuts (JSON)\" from the editor's command palette and put this into the list:\n" + codeBlock
	if far(e) || strings.Contains(from, "-server") {
		return name + " runs on another computer than OnlyBash, and its key bindings are there. " + hand, false
	}
	return install(name+" terminal", path, codeBlock, hand, func(b map[string]any) bool {
		key, _ := b["key"].(string)
		when, _ := b["when"].(string)
		command, _ := b["command"].(string)
		return strings.EqualFold(strings.ReplaceAll(key, " ", ""), "shift+enter") && !strings.HasPrefix(command, "-") &&
			(when == "" || strings.Contains(when, "terminalFocus") && !strings.Contains(when, "!terminalFocus"))
	})
}

func zed(e Env) (string, bool) {
	path := filepath.Join(e.Home, ".config", "zed", "keymap.json")
	if dir := e.Get("XDG_CONFIG_HOME"); dir != "" && e.GOOS == "linux" {
		path = filepath.Join(dir, "zed", "keymap.json")
	} else if e.GOOS == "windows" {
		path = filepath.Join(configDir(e), "Zed", "keymap.json")
	}
	hand := "To add the binding yourself, add this block to the keymap array in " + path + ":\n" + zedBlock
	if far(e) {
		return "Zed runs on another computer than OnlyBash, and its keymap is there. To add the binding yourself, run \"zed: open keymap\" and put this into the list:\n" + zedBlock, false
	}
	return install("Zed terminal", path, zedBlock, hand, func(b map[string]any) bool {
		where, _ := b["context"].(string)
		keys, _ := b["bindings"].(map[string]any)
		_, bound := keys["shift-enter"]
		return bound && strings.Contains(where, "Terminal")
	})
}

// install adds block to the list in the file at path, unless has finds one of
// its entries to be such a binding.
func install(name, path, block, hand string, has func(map[string]any) bool) (string, bool) {
	unchanged := func(why string) (string, bool) { return why + ", so it was left unchanged.\n" + hand, false }
	src, there, err := read(path)
	if errors.Is(err, errLink) {
		return unchanged(path + " is a symbolic link")
	} else if err != nil {
		return unchanged("Couldn't read " + path + " (" + disk.Explain(err).Error() + ")")
	}
	entries, err := list(src)
	if err != nil {
		return unchanged(path + " isn't a readable list of key bindings")
	}
	for _, b := range entries {
		if has(b) {
			return name + " Shift+Enter key binding already configured in " + path, true
		}
	}
	next, err := add(src, block)
	if err != nil {
		return unchanged("The binding could not be added to " + path)
	}
	return write(name, path, src, next, there, hand)
}

var (
	errLink = errors.New("a symbolic link")
	// aTable is an entry of alacritty.toml that says how bindings are written
	// there; a second form of the same would make the file invalid.
	aTable = lazyregexp.New(`(?m)^\s*(keyboard\s*=|keyboard\.bindings\s*=|\[keyboard\]|\[\s*keyboard\.bindings\s*\])`)
	aShift = lazyregexp.New(`(?s)\[\[\s*keyboard\.bindings\s*\]\][^\[]*`)
)

func alacrittySetup(e Env) (string, bool) {
	path := filepath.Join(e.Home, ".config", "alacritty", "alacritty.toml")
	if dir := e.Get("XDG_CONFIG_HOME"); dir != "" && e.GOOS != "windows" {
		path = filepath.Join(dir, "alacritty", "alacritty.toml")
	} else if e.GOOS == "windows" {
		path = filepath.Join(configDir(e), "alacritty", "alacritty.toml")
	}
	hand := "Alacritty from 0.16 on needs no binding. For an older one, add this to " + path + ":\n" + alacritty
	unchanged := func(why string) (string, bool) { return why + ", so it was left unchanged.\n" + hand, false }
	if far(e) {
		return "Alacritty runs on another computer than OnlyBash, and its settings are there.\n" + hand, false
	}
	src, there, err := read(path)
	switch {
	case errors.Is(err, errLink):
		return unchanged(path + " is a symbolic link")
	case err != nil:
		return unchanged("Couldn't read " + path + " (" + disk.Explain(err).Error() + ")")
	case aTable.MatchString(string(src)):
		return unchanged(path + " writes its key bindings in another form")
	}
	for _, b := range aShift.FindAllString(string(src), -1) {
		if l := strings.ToLower(b); (strings.Contains(l, `"return"`) || strings.Contains(l, `"enter"`)) && strings.Contains(l, `"shift"`) {
			return "Alacritty Shift+Enter key binding already configured in " + path, true
		}
	}
	next := string(src)
	if next != "" {
		next = strings.TrimRight(next, "\n") + "\n\n"
	}
	return write("Alacritty", path, src, []byte(next+alacritty), there, hand)
}

// configDir is where the desktop programs of a person keep their settings.
func configDir(e Env) string {
	switch dir := e.Get("XDG_CONFIG_HOME"); {
	case e.GOOS == "darwin":
		return filepath.Join(e.Home, "Library", "Application Support")
	case e.GOOS == "windows":
		if dir := e.Get("APPDATA"); dir != "" {
			return dir
		}
		return filepath.Join(e.Home, "AppData", "Roaming")
	case dir != "":
		return dir
	}
	return filepath.Join(e.Home, ".config")
}

// read is the file, nothing when there is none.
func read(path string) (src []byte, there bool, err error) {
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	case err != nil:
		return nil, false, err
	case fi.Mode()&fs.ModeSymlink != 0:
		return nil, true, errLink
	}
	src, err = disk.ReadRegular(path, 4<<20)
	return src, true, err
}

// write puts next at path, with a copy of what was there beside it.
func write(name, path string, was, next []byte, there bool, hand string) (string, bool) {
	kept, perm := "", fs.FileMode(0o644)
	if there {
		id := make([]byte, 4)
		_, _ = rand.Read(id)
		kept = path + "." + hex.EncodeToString(id) + ".bak"
		fi, err := os.Stat(path)
		if err == nil {
			perm = fi.Mode().Perm()
			err = os.WriteFile(kept, was, 0o600)
		}
		if err != nil {
			return "Couldn't back up " + path + "; not modifying it.\n" + hand, false
		}
		kept = "\nThe file as it was: " + kept
	} else if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "Couldn't make " + filepath.Dir(path) + " (" + disk.Explain(err).Error() + ").\n" + hand, false
	}
	if err := disk.Overwrite(path, next, perm); err != nil {
		return "Couldn't update " + path + " (" + disk.Explain(err).Error() + "), so it was left unchanged.\n" + hand, false
	}
	return "Installed " + name + " Shift+Enter key binding in " + path + kept, true
}
