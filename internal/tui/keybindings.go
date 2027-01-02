package tui

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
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
  "$docs": "https://code.claude.com/docs/en/keybindings",
  "bindings": [
    {
      "context": "Chat",
      "bindings": {
      }
    }
  ]
}
`

// keyFile is what keybindings.json says.
type keyFile struct {
	// keys has the key each binding stands for, "none", or "/name" to run a
	// command. Of Claude Code's form the name is "Context\x00key", and a key
	// may be a chord of two: "ctrl+k ctrl+s".
	keys map[string]string
	rows []string // the bindings, for /keybindings
	not  []string // what has no effect, and why
}

// claudeActions are the actions of Claude Code that OnlyBash has, by context,
// with the key that does each.
var claudeActions = map[string]map[string]string{
	"Global": {
		"app:interrupt": "ctrl+c", "app:exit": "ctrl+d", "app:redraw": "ctrl+l", "app:toggleTodos": "ctrl+t",
		"app:toggleReplTab": "/diff", "app:diffFileListUp": "ctrl+up", "app:diffFileListDown": "ctrl+down",
		"app:toggleTranscript": "ctrl+o", "history:search": "ctrl+r", "history:previous": "up", "history:next": "down",
	},
	"Chat": {
		"chat:cancel": "esc", "chat:clearInput": "ctrl+l", "chat:clearScreen": "ctrl+l", "chat:killAgents": "ctrl+x ctrl+k",
		"chat:cycleMode": "shift+tab", "chat:modelPicker": "alt+p", "chat:increaseEffort": "shift+up", "chat:decreaseEffort": "shift+down",
		"chat:thinkingToggle": "alt+t", "chat:submit": "enter", "chat:queueSubmit": "ctrl+x enter", "chat:sendNow": "ctrl+x ctrl+s", "chat:newline": "ctrl+j",
		"chat:undo": "ctrl+_", "chat:externalEditor": "ctrl+g", "chat:stash": "ctrl+s", "chat:imagePaste": "ctrl+v",
	},
	"DiffPanel": {"app:cycleDiffBase": "ctrl+x b"},
	"Autocomplete": {
		"autocomplete:accept": "tab", "autocomplete:dismiss": "esc", "autocomplete:previous": "up", "autocomplete:next": "down",
	},
	"HistorySearch": {
		"historySearch:next": "ctrl+r", "historySearch:accept": "enter", "historySearch:cancel": "ctrl+c", "historySearch:cycleScope": "ctrl+s",
	},
}

// dialogActions are those of the dialogs, as "context action=key …". Their
// keys are this program's, and what a dialog has no use for does nothing.
const dialogActions = `Confirmation confirm:yes=enter confirm:no=esc confirm:previous=up confirm:next=down confirm:toggle=space confirm:cycleMode=shift+tab
Select select:next=down select:previous=up select:pageUp=pgup select:pageDown=pgdown select:first=home select:last=end select:accept=enter select:cancel=esc
MessageSelector select:next=down select:previous=up select:accept=enter select:cancel=esc
Settings select:accept=enter confirm:no=esc settings:search=/ settings:sortByTokens=t settings:periodDay=d settings:periodWeek=w settings:retry=r
Tabs tabs:next=right tabs:previous=left
Help help:dismiss=esc
Transcript transcript:exit=esc
Scroll scroll:pageUp=pgup scroll:pageDown=pgdown scroll:halfPageUp=pgup scroll:halfPageDown=pgdown scroll:fullPageUp=ctrl+pgup scroll:fullPageDown=ctrl+pgdown scroll:lineUp=ctrl+shift+up scroll:lineDown=ctrl+shift+down scroll:top=ctrl+home scroll:bottom=ctrl+end selection:extendLeft=shift+left selection:extendRight=shift+right selection:extendUp=shift+up selection:extendDown=shift+down selection:extendLineStart=shift+home selection:extendLineEnd=shift+end
Task task:background=ctrl+b
ThemePicker theme:toggleSyntaxHighlighting=ctrl+t
Footer footer:up=up footer:down=down footer:openSelected=enter footer:clearSelection=esc footer:close=x
DiffDialog diff:dismiss=esc diff:back=esc diff:nextSource=tab diff:previousFile=up diff:nextFile=down diff:viewDetails=enter scroll:pageUp=pgup scroll:pageDown=pgdown scroll:top=home scroll:bottom=end
ModelPicker modelPicker:decreaseEffort=left modelPicker:increaseEffort=right modelPicker:thisSessionOnly=ctrl+s
EffortSlider effortSlider:decreaseEffort=left effortSlider:increaseEffort=right effortSlider:toggleUltracode=tab effortSlider:thisSessionOnly=s
PermissionPrompt permissionPrompt:allowBlocked=ctrl+x_y permissionPrompt:allowBlockedOnce=ctrl+x_o permissionPrompt:dismissBlocked=ctrl+x_d
Plugin plugin:toggle=space`

// dialogKey is the key of an action in dialogActions, "" when there is none.
// With no action it only tells whether the context exists.
//
//go:noinline
func dialogKey(context, action string) (key string, ok bool) {
	_, line, ok := strings.Cut("\n"+dialogActions, "\n"+context+" ")
	if !ok || action == "" {
		return "", ok
	}
	line, _, _ = strings.Cut(line, "\n")
	_, key, ok = strings.Cut(" "+line, " "+action+"=")
	key, _, _ = strings.Cut(key, " ")
	return strings.Replace(key, "_", " ", 1), ok
}

// claudeAction is the key that does an action in a context. An action of
// Global or Chat may stand in either.
func claudeAction(context, action string) (string, bool) {
	if name, ok := strings.CutPrefix(action, "command:"); ok && name != "" {
		return "/" + strings.TrimPrefix(name, "/"), true
	}
	key, ok := claudeActions[context][action]
	if !ok {
		key, ok = dialogKey(context, action)
	}
	if !ok && (context == "Global" || context == "Chat") {
		if key, ok = claudeActions["Chat"][action]; !ok {
			key, ok = claudeActions["Global"][action]
		}
	}
	return key, ok
}

// reservedKeys cannot be bound, as in Claude Code.
var reservedKeys = map[string]string{
	"ctrl+c": i18n.Mark("it always interrupts"), "ctrl+d": i18n.Mark("it always exits"), "ctrl+m": i18n.Mark("it arrives as Enter"),
	"ctrl+[": i18n.Mark("it arrives as Escape"), "ctrl+i": i18n.Mark("it arrives as Tab"), "ctrl+h": i18n.Mark("it arrives as Backspace"),
}

// keyNames are the names of the keys that a terminal can send.
var keyNames = sync.OnceValue(func() map[string]bool {
	names := map[string]bool{}
	for t := tea.KeyType(-128); t < 128; t++ {
		if n := (tea.Key{Type: t}).String(); n != "" {
			names[n] = true
		}
	}
	return names
})

// claudeKey is one keystroke in this program's spelling.
func claudeKey(text string) (string, error) {
	parts := strings.Split(strings.ToLower(text), "+")
	key := parts[len(parts)-1]
	var ctrl, alt, shift bool
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "ctrl", "control":
			ctrl = true
		case "alt", "opt", "option", "meta":
			alt = true
		case "shift":
			shift = true
		case "cmd", "command", "super", "win":
			return "", errs.Errorf("the terminal does not send %s here", p)
		default:
			return "", errs.Errorf("%q is not a modifier", p)
		}
	}
	if k, ok := map[string]string{"escape": "esc", "return": "enter", "pageup": "pgup", "pagedown": "pgdown", "space": " "}[key]; ok {
		key = k
	}
	letter := len([]rune(key)) == 1 && key != " "
	switch {
	case key == "":
		return "", errs.Errorf("%q names no key", text)
	case ctrl && (key == "_" || shift && key == "-"):
		key = "ctrl+_"
	case ctrl && shift && letter:
		return "", errors.New("the terminal does not tell it from the key without Shift")
	case ctrl && shift:
		key = "ctrl+shift+" + key
	case ctrl:
		key = "ctrl+" + key
	case shift && letter:
		key = strings.ToUpper(key)
	case shift && key == "enter": // they come as the same (keyboard.go)
		alt = true
	case shift:
		key = "shift+" + key
	}
	if why := reservedKeys[key]; why != "" {
		return "", errors.New(i18n.Look(why))
	}
	if len([]rune(key)) > 1 && !keyNames()[key] {
		return "", errs.Errorf("the terminal does not send %s", key)
	}
	if alt {
		key = "alt+" + key
	}
	return key, nil
}

// readKeybindings reads keybindings.json in Claude Code's form, or in the one
// from before: {"bindings": {"<key>": "<action or key>"}}, where "none"
// disables the key. Missing file: none.
func readKeybindings() (keyFile, error) {
	f := keyFile{keys: map[string]string{}}
	data, err := disk.ReadFile(keybindingsPath())
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	var file struct {
		Bindings json.RawMessage `json:"bindings"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return f, errs.Errorf("%s: %w", keybindingsPath(), err)
	}
	if !strings.HasPrefix(string(file.Bindings), "[") {
		return f, f.oldForm(file.Bindings)
	}
	var blocks []struct {
		Context  string             `json:"context"`
		Bindings map[string]*string `json:"bindings"`
	}
	if err := json.Unmarshal(file.Bindings, &blocks); err != nil {
		return f, errs.Errorf("%s: %w", keybindingsPath(), err)
	}
	for _, b := range blocks {
		if _, dialog := dialogKey(b.Context, ""); !dialog && claudeActions[b.Context] == nil {
			if len(b.Bindings) > 0 {
				f.not = append(f.not, i18n.N(len(b.Bindings), "context %[2]s (%[1]d binding): OnlyBash has no such context", "context %[2]s (%[1]d bindings): OnlyBash has no such context", termtext.Printable(b.Context)))
			}
			continue
		}
		for _, text := range slices.Sorted(maps.Keys(b.Bindings)) {
			f.add(b.Context, text, b.Bindings[text])
		}
	}
	return f, nil
}

func (f *keyFile) add(context, text string, action *string) {
	shown := context + " " + termtext.Printable(text)
	strokes := strings.Fields(text)
	if len(strokes) == 0 || len(strokes) > 2 {
		f.not = append(f.not, shown+i18n.T(": a binding is one key or two"))
		return
	}
	for i, s := range strokes {
		k, err := claudeKey(s)
		if err != nil {
			f.not = append(f.not, shown+": "+termtext.Printable(err.Error()))
			return
		}
		strokes[i] = k
	}
	to, does := "none", i18n.T("nothing")
	if action != nil {
		does = termtext.Printable(*action)
		var ok bool
		if to, ok = claudeAction(context, *action); !ok {
			f.not = append(f.not, shown+i18n.F(": OnlyBash has no action %s there", does))
			return
		}
	}
	f.rows = append(f.rows, shown+" → "+does)
	if context == "Global" && action != nil && strings.HasPrefix(*action, "history:") {
		context = "Chat" // a dialog has its own use for ↑ and ↓
	}
	f.keys[context+"\x00"+strings.Join(strokes, " ")] = to
}

func (f *keyFile) oldForm(raw json.RawMessage) error {
	var bindings map[string]string
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &bindings); err != nil {
			return errs.Errorf("%s: %w", keybindingsPath(), err)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(bindings)) {
		v := strings.ToLower(strings.TrimSpace(bindings[k]))
		k = strings.ToLower(strings.TrimSpace(k))
		if a, ok := keyActions[v]; ok {
			v = a
		}
		if v != "none" {
			if _, ok := keyMsgFor(v); !ok {
				return errs.Errorf("%s: %q is not an action or key", keybindingsPath(), v)
			}
		}
		if len([]rune(k)) == 1 {
			return errs.Errorf("%s: %q would stop that character being typed; bind keys with a modifier", keybindingsPath(), k)
		}
		f.keys[k] = v
		f.rows = append(f.rows, k+" → "+v)
	}
	return nil
}

// KeybindingProblems are the parts of keybindings.json without effect.
func KeybindingProblems() []string {
	f, err := readKeybindings()
	if err != nil {
		return []string{err.Error()}
	}
	return f.not
}

// keyMsgFor builds the key event a binding stands for.
func keyMsgFor(name string) (tea.KeyMsg, bool) {
	if rest, ok := strings.CutPrefix(name, "alt+"); ok {
		k, ok := keyMsgFor(rest)
		k.Alt = true
		return k, ok
	}
	if name == "space" || name == " " {
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}, true
	}
	for t := tea.KeyType(-128); t < 128 && name != ""; t++ {
		if (tea.Key{Type: t}).String() == name {
			return tea.KeyMsg{Type: t}, true
		}
	}
	if c, ok := strings.CutPrefix(name, "ctrl+"); ok && len(c) == 1 && c[0] >= 'a' && c[0] <= 'z' {
		return tea.KeyMsg{Type: tea.KeyCtrlA + tea.KeyType(c[0]-'a')}, true
	}
	if r := []rune(name); len(r) == 1 {
		return tea.KeyMsg{Type: tea.KeyRunes, Runes: r}, true
	}
	return tea.KeyMsg{}, false
}

// keyContexts are Claude Code's contexts that hold now, the nearest first.
// dialog says that a dialog or a search has the keys, field that a letter is
// text there.
func (m *model) keyContexts() (names string, dialog, field bool) {
	_, panel := m.openPanel()
	switch {
	case m.overlay != nil || m.find != nil && m.find.active:
		return "Global", true, true
	case panel:
		names, field = m.panelContexts()
		return names, true, field
	case m.questionReady():
		s := m.question
		return "Confirmation Select Global", true, s.comment || s.tab < len(s.questions) && s.cursor[s.tab] == s.otherRow(s.tab)
	case m.histSearch != nil:
		return "HistorySearch Global", true, true
	case m.menuOpen || m.mentionOpen || m.shellAid.open():
		return "Autocomplete Chat Global", false, false
	case m.showHelp:
		return "Help Chat Global", false, false
	case m.bgFocus || m.panelFocus:
		return "Footer Chat Global", false, false
	case m.commandRuns():
		return "Task Chat DiffPanel Scroll Global", false, false
	case m.stopped != nil && !m.running:
		return "PermissionPrompt Chat DiffPanel Scroll Global", false, false
	case m.planBeside() && m.side.plan.focus:
		return "Scroll Global", true, true
	case m.sideShown():
		return "Chat DiffPanel Scroll Global", false, false
	}
	return "Chat Scroll Global", false, false
}

// panelContexts are the contexts of the open panel. Where it is not known that
// a letter is no text, field is true.
func (m *model) panelContexts() (names string, field bool) {
	switch {
	case m.leaving != nil:
		return "Confirmation Select Global", false
	case m.transcript != nil:
		return "Transcript Scroll Global", m.find != nil && m.find.active
	case m.switchAsk != nil:
		return "Confirmation Select Global", false
	case m.picker != nil:
		return "ModelPicker Select Global", true
	case m.skillsPanel != nil:
		return "Settings Select Global", m.skillsPanel.searching
	case m.info != nil && (m.info.effort != nil || m.info.speed != nil):
		return "EffortSlider Select Global", m.info.effort.typing()
	case m.info != nil && m.info.help:
		return "Help Tabs Select Global", false
	case m.info != nil:
		return "Settings Tabs Select Global", m.info.config != nil || m.info.export != nil
	case m.pluginPanel != nil:
		return "Plugin Tabs Select Global", true
	case m.permPanel != nil:
		return "Tabs Select Global", true
	case m.rewindPanel != nil:
		return "MessageSelector Select Global", false
	case m.diff != nil:
		return "DiffDialog Select Global", false
	case m.themes != nil:
		return "ThemePicker Select Global", false
	case m.memoryPanel != nil, m.hooksPanel != nil, m.bg != nil, m.runs != nil:
		return "Select Global", false
	}
	return "Select Global", true
}

// binding is what keybindings.json has for a key, or a chord, here.
func (m *model) binding(key string, contexts []string) (string, bool) {
	if to, ok := m.keymap[key]; ok {
		return to, true
	}
	for _, c := range contexts {
		if to, ok := m.keymap[c+"\x00"+key]; ok {
			return to, true
		}
	}
	return "", false
}

// boundKey applies the keybindings to a key event. It returns the event to go
// on with and whether a binding made it, or done when nothing is left to do.
func (m *model) boundKey(msg tea.KeyMsg) (_ tea.KeyMsg, bound bool, cmd tea.Cmd, done bool) {
	key := msg.String()
	names, dialog, field := m.keyContexts()
	contexts := strings.Fields(names)
	first := m.chordKey
	m.chordKey = ""
	to, ok := "", false
	if first != "" && time.Since(m.chordKeyAt) < chordWait {
		if to, ok = m.binding(first+" "+key, contexts); ok {
			m.chordX = false
		}
	}
	if typed := msg.Type == tea.KeyRunes && !msg.Alt || msg.Type == tea.KeySpace; !ok && (msg.Paste || typed && field) {
		return msg, false, nil, false
	}
	if !ok {
		to, ok = m.binding(key, contexts)
	}
	if !ok {
		for _, c := range contexts {
			for k, does := range m.keymap {
				if strings.HasPrefix(k, c+"\x00"+key+" ") {
					m.chordKey, m.chordKeyAt = key, time.Now()
					ok = ok || does != "none"
				}
			}
		}
		// ctrl+x starts the program's own chords as well.
		return msg, false, nil, ok && key != "ctrl+x"
	}
	if to == "none" {
		return msg, false, nil, true
	}
	if strings.HasPrefix(to, "/") {
		if dialog {
			return msg, false, nil, true
		}
		if (m.running || m.compacting || m.shellRunning || m.moving) && !immediateCommand(to) {
			m.queued = append(m.queued, to)
			m.queuePlaceholder()
			return msg, false, nil, true
		}
		if m.unknownCommand(to) {
			return msg, false, m.lookUpCommand(to), true
		}
		return msg, false, m.execCommandArgs(to, ""), true
	}
	if second, ok := strings.CutPrefix(to, "ctrl+x "); ok {
		m.startChord()
		to = second
	}
	k, _ := keyMsgFor(to)
	return k, true, nil, false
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
	m.aside.keys.changed()
	f, err := readKeybindings()
	if err != nil {
		m.sessionReply("/keybindings", m.errText(err, "/keybindings"), true)
		return
	}
	m.keymap = f.keys
	var b textBuilder
	if created {
		b.WriteString(i18n.F("Created %s.", path))
	} else {
		b.WriteString(i18n.F("Keybindings: %s (reloaded).", path))
	}
	for _, r := range f.rows {
		b.WriteString("\n  " + r)
	}
	if len(f.not) > 0 {
		b.WriteString("\n" + i18n.T("Without effect:"))
		for _, n := range f.not {
			b.WriteString("\n  " + n)
		}
	}
	for _, c := range []string{"Global", "Chat", "Autocomplete", "HistorySearch", "DiffPanel"} {
		b.WriteString("\n" + c + ": " + strings.Join(slices.Sorted(maps.Keys(claudeActions[c])), ", "))
	}
	b.WriteString("\n" + i18n.T("In dialogs, with their keys:") + "\n" + dialogActions + "\n" + i18n.F("Also command:NAME, and null to unbind. The form is Claude Code's: %s. A change counts at the next key.", `{"bindings": [{"context": "Chat", "bindings": {"ctrl+e": "chat:externalEditor"}}]}`))
	m.sessionReply("/keybindings", b.String(), false)
}
