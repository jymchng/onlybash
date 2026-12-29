package tui

// Making and changing a theme of your own in /theme, with each colour shown at
// once, after Claude Code's documentation of custom themes.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/i18n"
)

// newTheme stands for "New custom theme…" in the list; no theme has the name.
const newTheme = ""

func (p *themePicker) addNew() {
	p.names, p.rows = append(p.names, newTheme), append(p.rows, i18n.T("New custom theme…"))
}

type themeEditor struct {
	_    [0]func()
	slug string
	// file is the theme's file: keys that mean nothing here stay in it.
	file    map[string]any
	naming  bool // the name of a new theme is typed
	typing  bool // a colour is typed
	text    string
	sel     int // 0 is the preset it starts from, then themeTokens
	problem string
}

func (e *themeEditor) overrides() map[string]any {
	o, _ := e.file["overrides"].(map[string]any)
	if o == nil {
		o = map[string]any{}
		e.file["overrides"] = o
	}
	return o
}

func (e *themeEditor) base() string {
	b, _ := e.file["base"].(string)
	if !slices.ContainsFunc(themes, func(t themeEntry) bool { return t.name == b }) {
		b = themes[0].name
	}
	return b
}

// editTheme opens the editor on a theme from a file.
func (m *model) editTheme(slug string) {
	say := func(text string) { m.themes.edit = &themeEditor{slug: slug, problem: text} }
	if strings.Contains(slug, ":") {
		say(i18n.T("This theme belongs to a plugin and cannot be changed here."))
		return
	}
	data, err := readTheme(slug)
	e := &themeEditor{slug: slug}
	if err == nil {
		err = json.Unmarshal(data, &e.file)
	}
	if err != nil {
		say(m.errText(err, "/theme"))
		return
	}
	if e.file == nil {
		e.file = map[string]any{}
	}
	m.themes.edit = e
}

// save writes the theme to OnlyBash's folder, which goes before Claude Code's:
// a theme from there is changed in a copy.
func (e *themeEditor) save() error {
	data, err := json.MarshalIndent(e.file, "", "  ")
	if err != nil {
		return err
	}
	dir := themeDirs()[0]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return disk.Replace(filepath.Join(dir, e.slug+".json"), append(data, '\n'), 0o600)
}

// themeSlug is the file's name for a theme's name.
func themeSlug(name string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_'
	}), "-")
}

// create begins the theme called what was typed, from the theme in use.
func (m *model) createTheme(e *themeEditor) error {
	name := strings.TrimSpace(e.text)
	slug := themeSlug(name)
	switch {
	case slug == "" || len(slug) > 60:
		return errors.New(i18n.T("a name needs letters or digits, 60 at most"))
	case slices.ContainsFunc(themeFiles(), func(s string) bool { return strings.EqualFold(s, slug) }):
		return errors.New(i18n.F("there is a theme custom:%s already", slug))
	}
	e.slug, e.file = slug, map[string]any{"name": name, "overrides": map[string]any{}}
	e.file["base"] = m.themes.was
	if from, ok := strings.CutPrefix(m.themes.was, "custom:"); ok {
		var old themeEditor
		if data, err := readTheme(from); err == nil && json.Unmarshal(data, &old.file) == nil && old.file != nil {
			e.file["base"], e.file["overrides"] = old.base(), old.overrides()
		}
	} else if m.themes.was == "auto" && lightTerminal.Load() {
		e.file["base"] = "light"
	}
	e.file["base"] = e.base()
	if err := e.save(); err != nil {
		return err
	}
	e.naming, e.text, e.sel = false, "", 1
	return nil
}

// preview draws with the theme as it is in the editor, and with colour for the
// marked token when it is one.
func (m *model) preview(e *themeEditor, colour string) {
	data, err := json.Marshal(e.file)
	if err != nil {
		return
	}
	t, err := parseTheme(e.slug, data)
	if err != nil {
		return
	}
	if c := themeColour(colour); c != "" && e.sel > 0 {
		*t.colour(e.sel - 1) = c
	}
	activeTheme.Store(&themeChoice{"custom:" + e.slug, t.styles()})
	m.styles = newStyles(m.opts.Plain)
}

func (m *model) handleThemeEditKey(msg tea.KeyMsg) tea.Cmd {
	e, key := m.themes.edit, msg.String()
	had := e.problem
	e.problem = ""
	switch {
	case key == "ctrl+c", key == "esc" && !e.typing:
		m.closeThemeEditor()
	case e.file == nil && !e.naming:
		if key != "enter" {
			e.problem = had
			return nil
		}
		m.closeThemeEditor()
	case e.naming || e.typing:
		m.typeInTheme(e, msg)
	case key == "up":
		e.sel = max(0, e.sel-1)
	case key == "down":
		e.sel = min(len(themeTokens), e.sel+1)
	case e.sel == 0 && (key == "left" || key == "right" || key == "enter" || key == " "):
		i := slices.IndexFunc(themes, func(t themeEntry) bool { return t.name == e.base() })
		if key == "left" {
			i += len(themes) - 2
		}
		e.file["base"] = themes[(i+1)%len(themes)].name
		m.keepTheme(e)
	case key == "enter":
		e.text, _ = e.overrides()[themeTokens[e.sel-1].name].(string)
		e.typing = true
	case e.sel > 0 && (key == "backspace" || key == "delete"):
		delete(e.overrides(), themeTokens[e.sel-1].name)
		m.keepTheme(e)
	}
	return nil
}

// keepTheme saves the theme after a change and draws with it.
func (m *model) keepTheme(e *themeEditor) {
	if err := e.save(); err != nil {
		e.problem = m.errText(err, "/theme")
	}
	m.preview(e, "")
}

func (m *model) typeInTheme(e *themeEditor, msg tea.KeyMsg) {
	switch key := msg.String(); {
	case key == "esc":
		e.typing, e.text = false, ""
		m.preview(e, "")
		return
	case key == "enter" && e.naming:
		if err := m.createTheme(e); err != nil {
			e.problem = m.errText(err, "/theme")
			return
		}
		m.preview(e, "")
		return
	case key == "enter":
		switch {
		case strings.TrimSpace(e.text) == "":
			delete(e.overrides(), themeTokens[e.sel-1].name)
		case themeColour(e.text) == "":
			e.problem = i18n.T("Not a colour. ") + i18n.Look(colourForms)
			return
		default:
			e.overrides()[themeTokens[e.sel-1].name] = strings.TrimSpace(e.text)
		}
		e.typing, e.text = false, ""
		m.keepTheme(e)
		return
	case key == "backspace":
		if r := []rune(e.text); len(r) > 0 {
			e.text = string(r[:len(r)-1])
		}
	case key == "ctrl+u":
		e.text = ""
	case msg.Type == tea.KeyRunes, msg.Type == tea.KeySpace:
		text := string(msg.Runes)
		if text == "" {
			text = " "
		}
		e.text += cleanLine(text)
	}
	if e.typing {
		m.preview(e, e.text)
	}
}

var colourForms = i18n.Mark("Write #rrggbb, rgb(r,g,b), ansi256(n) or ansi:name")

// closeThemeEditor goes back to the list, on the theme that was edited.
func (m *model) closeThemeEditor() {
	e, was := m.themes.edit, m.themes.was
	p := m.themeList()
	p.addNew()
	p.was = was
	p.sel = max(0, slices.Index(p.names, "custom:"+e.slug))
	if e.naming {
		p.sel = len(p.names) - 1
	}
	m.themes = p
	m.showTheme(firstNonEmptyStr(p.names[p.sel], was))
}

func (m *model) renderThemeEditor(width int) string {
	e, st := m.themes.edit, m.styles
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n")
	line := cutLines(&b, "  ", max(10, width-4))
	end := func(keys string) string {
		if e.problem != "" {
			b.WriteString("\n")
			line(st.red.Render(e.problem))
		}
		b.WriteString("\n")
		line(st.dim.Render(keys))
		return b.String()
	}
	switch {
	case e.naming:
		line(i18n.T("New custom theme") + "\n")
		line(i18n.T("Name: ") + e.text + "█")
		return end(i18n.T("enter to go on · esc to go back"))
	case e.file == nil:
		line(i18n.T("Theme") + " custom:" + e.slug)
		return end(i18n.T("enter or esc to go back"))
	}
	line(i18n.T("Theme") + " custom:" + e.slug + "\n")
	row := func(i int, name, value, what string) {
		text := name + strings.Repeat(" ", max(1, 23-len(name))) + value + strings.Repeat(" ", max(1, 20-lipgloss.Width(value))) + st.dim.Render(what)
		if i == e.sel {
			text = st.cyan.Render("❯ "+name) + text[len(name):]
		} else {
			text = "  " + text
		}
		line(text)
	}
	room, n := max(4, m.height-16), len(themeTokens)+1
	first := max(0, min(e.sel-room/2, n-room))
	for i := first; i < min(n, first+room); i++ {
		if i == 0 {
			row(0, "base", "‹ "+e.base()+" ›", i18n.T("the colours it starts from"))
			continue
		}
		t := themeTokens[i-1]
		value, _ := e.overrides()[t.name].(string)
		if i == e.sel && e.typing {
			value = e.text + "█"
		}
		if value = cleanLine(value); themeColour(strings.TrimSuffix(value, "█")) != "" {
			value = coloured(themeColour(strings.TrimSuffix(value, "█")), "").Render("■ ") + value
		}
		row(i, t.name, firstNonEmptyStr(value, "–"), i18n.Look(t.what))
	}
	b.WriteString("\n")
	for _, s := range []string{st.accent.Render("❯ "+i18n.T("your prompt")) + "  " + st.goal.Render(i18n.T("a question")) + "  " + st.cyan.Render(i18n.T("a path")) + "  " + st.dim.Render(i18n.T("a hint")),
		st.green.Render("✓ "+i18n.T("done")) + "  " + st.red.Render("✗ "+i18n.T("failed")) + "  " + st.yellow.Render("⚠ "+i18n.T("careful")),
		st.behindDiff("+", st.green.Render("+ "+i18n.T("added line"))) + "  " + st.behindDiff("-", st.red.Render("- "+i18n.T("removed line")))} {
		line(s)
	}
	switch {
	case e.typing:
		b.WriteString("\n")
		line(st.dim.Render(i18n.Look(colourForms)))
		return end(i18n.T("enter to keep · esc to leave it"))
	case e.sel == 0:
		return end(i18n.T("←/→ to choose · ↑/↓ to move · esc to go back"))
	}
	return end(i18n.T("enter to set the colour · backspace to remove it · ↑/↓ to move · esc to go back"))
}

// themeWatch looks at the file of the theme in use.
type themeWatch struct {
	name  string
	stamp time.Time
	size  int64
}

var watchedTheme atomic.Pointer[themeWatch]

type themeTickMsg struct{ of *themeWatch }

const themeLook = 2 * time.Second

// watchTheme has a changed file count while OnlyBash runs.
func (m *model) watchTheme() tea.Cmd {
	slug, ok := strings.CutPrefix(themeName(), "custom:")
	if !ok || m.opts.Plain {
		return nil
	}
	if w := watchedTheme.Load(); w != nil && w.name == slug {
		return nil
	}
	w := &themeWatch{name: slug}
	w.stamp, w.size = themeStamp(slug)
	watchedTheme.Store(w)
	return w.next()
}

func (w *themeWatch) next() tea.Cmd {
	return tea.Tick(themeLook, func(time.Time) tea.Msg { return themeTickMsg{w} })
}

func (m *model) themeTick(msg themeTickMsg) tea.Cmd {
	w := msg.of
	if w != watchedTheme.Load() {
		return nil // another theme is watched
	}
	if themeName() != "custom:"+w.name && m.themes == nil {
		watchedTheme.Store(nil)
		return m.watchTheme()
	}
	if stamp, size := themeStamp(w.name); m.themes == nil && (stamp != w.stamp || size != w.size) {
		w.stamp, w.size = stamp, size
		m.reloadTheme()
	}
	return w.next()
}

func themeStamp(slug string) (time.Time, int64) {
	path := pluginThemes()[slug]
	if !strings.Contains(slug, ":") {
		for _, dir := range themeDirs() {
			if path = filepath.Join(dir, slug+".json"); fileIsThere(path) {
				break
			}
		}
	}
	if info, err := os.Stat(path); err == nil {
		return info.ModTime(), info.Size()
	}
	return time.Time{}, 0
}

func fileIsThere(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
