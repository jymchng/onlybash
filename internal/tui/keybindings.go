package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// keyActions name the TUI's keys by what they do, for keybindings.json.
var keyActions = map[string]string{
	"submit":          "enter",
	"interrupt":       "esc",
	"cycle-mode":      "shift+tab",
	"help":            "?",
	"exit":            "ctrl+d",
	"expand":          "ctrl+o",
	"clear-input":     "ctrl+u",
	"history-prev":    "up",
	"history-next":    "down",
	"complete":        "tab",
	"clear-screen":    "ctrl+l",
	"search":          "ctrl+f",
	"history-search":  "ctrl+r",
	"external-editor": "ctrl+g",
}

// keybindingsPath is ~/.onlybash/keybindings.json.
func keybindingsPath() string { return filepath.Join(config.Home(), "keybindings.json") }

const keybindingsTemplate = `{
  "bindings": {
  }
}
`

// loadKeybindings reads keybindings.json: {"bindings": {"<key>": "<action
// or key>"}}. A binding of "none" disables the key. Missing file: none.
func loadKeybindings() (map[string]string, error) {
	data, err := os.ReadFile(keybindingsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Bindings map[string]string `json:"bindings"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, errs.Errorf("%s: %w", keybindingsPath(), err)
	}
	out := map[string]string{}
	for k, v := range f.Bindings {
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.ToLower(strings.TrimSpace(v))
		if a, ok := keyActions[v]; ok {
			v = a
		}
		if v != "none" {
			if _, ok := keyMsgFor(v); !ok {
				return nil, errs.Errorf("%s: %q is not an action or key", keybindingsPath(), v)
			}
		}
		if len([]rune(k)) == 1 {
			return nil, errs.Errorf("%s: %q would stop that character being typed; bind keys with a modifier", keybindingsPath(), k)
		}
		out[k] = v
	}
	return out, nil
}

// keyMsgFor builds the key event a binding stands for.
func keyMsgFor(name string) (tea.KeyMsg, bool) {
	if rest, ok := strings.CutPrefix(name, "alt+"); ok {
		k, ok := keyMsgFor(rest)
		k.Alt = true
		return k, ok
	}
	named := map[string]tea.KeyType{
		"enter": tea.KeyEnter, "esc": tea.KeyEsc, "tab": tea.KeyTab, "shift+tab": tea.KeyShiftTab,
		"backspace": tea.KeyBackspace, "up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft,
		"right": tea.KeyRight, "home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
		"shift+up": tea.KeyShiftUp, "shift+down": tea.KeyShiftDown, "ctrl+_": tea.KeyCtrlUnderscore, "delete": tea.KeyDelete,
	}
	if t, ok := named[name]; ok {
		return tea.KeyMsg{Type: t}, true
	}
	if c, ok := strings.CutPrefix(name, "ctrl+"); ok && len(c) == 1 && c[0] >= 'a' && c[0] <= 'z' {
		return tea.KeyMsg{Type: tea.KeyCtrlA + tea.KeyType(c[0]-'a')}, true
	}
	if r := []rune(name); len(r) == 1 {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: r}, true
	}
	return tea.KeyMsg{}, false
}

// remapKey applies the keybindings to a key event: the bound action's key,
// or ok false when the key is disabled.
func (m *model) remapKey(msg tea.KeyMsg) (tea.KeyMsg, bool) {
	to, bound := m.keymap[msg.String()]
	if !bound {
		return msg, true
	}
	if to == "none" {
		return msg, false
	}
	k, _ := keyMsgFor(to)
	return k, true
}

// keybindingsCommand runs /keybindings: it creates keybindings.json if
// there is none, reloads it, and lists the bindings and actions.
func (m *model) keybindingsCommand() {
	path := keybindingsPath()
	created := false
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
			created = disk.Replace(path, []byte(keybindingsTemplate), 0o600) == nil
		}
	}
	km, err := loadKeybindings()
	if err != nil {
		m.sessionReply("/keybindings", m.errText(err, "/keybindings"), true)
		return
	}
	m.keymap = km
	var b textBuilder
	if created {
		b.WriteString("Created " + path + ".")
	} else {
		b.WriteString("Keybindings: " + path + " (reloaded).")
	}
	keys := make([]string, 0, len(km))
	for k := range km {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "\n  %s → %s", k, km[k])
	}
	actions := make([]string, 0, len(keyActions))
	for a, k := range keyActions {
		actions = append(actions, a+" ("+k+")")
	}
	sort.Strings(actions)
	b.WriteString("\nFormat: {\"bindings\": {\"ctrl+j\": \"submit\", \"ctrl+e\": \"none\"}} · actions: " + strings.Join(actions, ", ") + ", or any key name. Run /keybindings again after editing.")
	m.sessionReply("/keybindings", b.String(), false)
}
