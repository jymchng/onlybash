package tui

// The slider of /effort, as Claude Code draws it: the levels on a line from
// faster to smarter, the ultracode switch beside it, and what the choice means
// below. The place for a level of one's own (effort_own.go) is OnlyBash's.

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
)

var (
	effortSliderHint = i18n.Mark("←/→ to adjust · s to use this session only · enter to save · esc to cancel")
	effortMaxHint    = i18n.Mark("←/→ to adjust · enter to use this session only · esc to cancel")
	effortOwnHint    = i18n.Mark("enter to save · ctrl+s to use this session only · ← to go back · esc to cancel")
)

type effortSlider struct {
	_             [0]func()
	levels        []string
	takenAs       []string // what the model runs at for each
	sel           int
	ultra, wasOn  bool
	withUltracode bool
	was           string     // the level in force
	standsAt      string     // where it was opened
	limit         string     // maxEffortLevel, when it hides levels
	own           *effortOwn // nil: the model takes no level of one's own
}

// openEffort opens the slider. False: there is nothing to slide, as the model
// takes no level or the variable has set it.
func (m *model) openEffort() bool {
	id, provider := m.currentModelName(), m.provider
	if e := m.viewedEntry(); e != nil && e.Provider != "" {
		provider = e.Provider
	}
	now := m.effortFor(provider, id)
	if m.opts.ScreenReader != "" || now.from == envvar.EffortLevel {
		return false
	}
	saved := m.opts.SavedEffort
	v := &effortSlider{wasOn: m.opts.ultracodeOn(), withUltracode: !m.opts.workflowsOff(), was: now.level, limit: saved.Cap(id)}
	v.ultra = v.wasOn
	v.levels, v.takenAs, _ = m.effortLevels(provider, id)
	if len(v.levels) < 2 {
		return false
	}
	if saved.TakesOwn(provider, id) {
		v.own = &effortOwn{typing: ownLevel(now.level), text: now.level}
		if !v.own.typing {
			v.own.text = ""
		}
	}
	if v.sel = slices.Index(v.levels, now.level); v.sel < 0 {
		v.sel = max(0, slices.Index(v.levels, firstNonEmptyStr(now.taken, defaultEffort(id), "medium")))
	}
	v.standsAt = v.levels[v.sel]
	m.info = &infoSheet{tabs: []string{"Effort"}, effort: v}
	m.menuOpen, m.mentionOpen = false, false
	return true
}

// effortLevels are the levels that the model takes, what it runs at for each,
// and those above maxEffortLevel.
func (m *model) effortLevels(provider, id string) (levels, takenAs, above []string) {
	saved := m.opts.SavedEffort
	limit := saved.Cap(id)
	for i, l := range config.EffortLevels {
		if taken := saved.Taken(provider, id, l); taken != "" {
			levels, takenAs = append(levels, l), append(takenAs, taken)
		}
		if l == limit {
			above = config.EffortLevels[i+1:]
			break
		}
	}
	return levels, takenAs, above
}

func aboveLimit(limit string) string {
	return i18n.F("Nothing above %s: maxEffortLevel in the settings.", limit)
}

func (m *model) handleEffortKey(msg tea.KeyMsg) {
	v := m.info.effort
	if v.typing() && m.handleOwnEffortKey(msg) {
		return
	}
	switch key := msg.String(); key {
	case "esc", "ctrl+c", "q":
		m.info = nil
		m.sessionReply("/effort", i18n.T("Cancelled"), false)
	case "left", "h":
		v.sel = max(0, v.sel-1)
	case "right", "l":
		if v.sel == len(v.levels)-1 && v.own != nil {
			v.own.typing = true
		}
		v.sel = min(len(v.levels)-1, v.sel+1)
	case "home":
		v.sel = 0
	case "end":
		v.sel = len(v.levels) - 1
	case "c":
		if v.own != nil {
			v.own.typing = true
		}
	case "tab":
		v.ultra = v.withUltracode && !v.ultra
	case "enter", "s":
		m.applyEffort(v.levels[v.sel], key == "s")
	}
}

// applyEffort closes the slider and does what it shows.
func (m *model) applyEffort(level string, session bool) {
	v := m.info.effort
	m.info = nil
	c := effortChange{args: level, shown: "/effort"}
	if v.ultra != v.wasOn {
		if level == v.standsAt && (v.own == nil || !v.own.typing) || level == v.was { // only the switch was moved
			word := "off"
			if v.ultra {
				word = "on"
			}
			m.setUltracode(c.shown, word)
			return
		}
		c.ultra = &v.ultra
	}
	if session {
		c.args += " --session"
	}
	m.changeEffort(c)
}

// hint is the line of keys under the slider.
func (v *effortSlider) hint() string {
	switch {
	case v.typing():
		return i18n.Look(effortOwnHint)
	case v.levels[v.sel] == "max", v.ultra != v.wasOn && v.levels[v.sel] == v.standsAt: // the switch is never saved
		return i18n.Look(effortMaxHint)
	}
	return i18n.Look(effortSliderHint)
}

// effortTab draws it in the middle of the window; in a narrow one the switch
// stands below, and in one narrower than the line only the chosen level.
func (m *model) effortTab(width int) []string {
	v, st := m.info.effort, m.styles
	names, at, mark := "", 0, 0
	for i, l := range v.levels {
		if i > 0 {
			gap := 5
			if v.levels[i-1] == "xhigh" {
				gap++
			}
			names += strings.Repeat(" ", gap)
			at += gap
		}
		if names += st.hit(hitMove, i, i == v.sel); i == v.sel && !v.typing() {
			mark = at + (len(l)-1)/2
			names += v.colour(st, i)
		} else {
			names += st.dim.Render(l)
		}
		at += len(l)
	}
	full, small := at, at > width
	out := []string{}
	pad := func(w int) string { return strings.Repeat(" ", max(0, (width-w)/2)) }
	state := st.bold.Render("Ultracode") + "  " + st.dim.Render(i18n.T("off"))
	if v.ultra {
		state = effortColour("xhigh", 0).Bold(true).Render("Ultracode  " + i18n.T("on"))
	}
	toggles, toggle := st.hit(hitTab, 0, false), st.dim.Render(i18n.T("tab to toggle"))
	beside := v.withUltracode && full+6+lipgloss.Width(toggle)+1 <= width
	wide := full
	if beside {
		wide += 6 + lipgloss.Width(toggle) + 1
	}
	left := pad(wide)
	if small {
		one := v.colour(st, v.sel)
		if v.typing() {
			one = st.dim.Render(v.levels[v.sel])
		}
		w := lipgloss.Width(one) + 4 // with room for both arrows, so that the level stays in the middle
		line := strings.Repeat(" ", max(0, (width+5-w)/2-2))
		if v.sel > 0 {
			line += st.hit(hitMove, v.sel-1, false) + st.dim.Render("‹") + " "
		} else {
			line += "  "
		}
		if line += one; v.sel < len(v.levels)-1 {
			line += " " + st.hit(hitMove, v.sel+1, false) + st.dim.Render("›")
		}
		out = append(out, line)
		left = ""
	} else {
		fast, smart := i18n.T("Faster"), i18n.T("Smarter")
		bar := st.dim.Render(strings.Repeat("─", full))
		if !v.typing() {
			bar = st.dim.Render(strings.Repeat("─", mark)) + st.bold.Render("▲") + st.dim.Render(strings.Repeat("─", full-mark-1))
		}
		out = append(out, left+fast+strings.Repeat(" ", max(1, full-lipgloss.Width(fast+smart)))+smart, left+bar, left+names)
	}
	if beside {
		out[1] += "      " + toggles + state
		out[2] += "      " + toggles + toggle
	}
	say := func(at, text string) {
		for _, l := range strings.Split(ansi.Wordwrap(text, max(10, width-len(at)), ""), "\n") {
			out = append(out, at+l)
		}
	}
	ultra := "" // the line is there either way, so that nothing moves
	if v.ultra {
		ultra = left + st.dim.Render(ansi.Truncate(i18n.T("Ultracode: dynamic workflows on every task"), width-len(left), "…"))
	}
	out = append(out, ultra)
	about := ""
	if !beside && !small {
		about = "  "
	}
	if note := v.note(); note != "" {
		say(about, st.dim.Render(note))
	}
	if v.withUltracode && !beside {
		out = append(out, "", pad(lipgloss.Width(state))+toggles+state, pad(lipgloss.Width(toggle))+toggles+toggle)
	}
	if v.own != nil {
		if out[len(out)-1] != "" {
			out = append(out, "")
		}
		m.drawOwn(v.own, left, say)
	}
	return out
}

// note is what the chosen level means, "" for nothing to say.
func (v *effortSlider) note() string {
	l := v.levels[v.sel]
	var notes []string
	switch {
	case v.typing():
	case v.takenAs[v.sel] != l:
		notes = append(notes, i18n.F("%s runs as %s on this model.", l, v.takenAs[v.sel]))
	case l == "max":
		notes = append(notes, i18n.T("May use excessive tokens resulting in long response times or overthinking. Use sparingly for the hardest tasks."))
	}
	if v.limit != "" {
		notes = append(notes, aboveLimit(v.limit))
	}
	return strings.Join(notes, " ")
}

// colour is a level's name when it is chosen; one that runs as another stays
// dim.
func (v *effortSlider) colour(st *styles, i int) string {
	l := v.levels[i]
	if v.takenAs[i] != l {
		return st.dim.Render(l)
	}
	if st.plain {
		return l
	}
	out := ""
	if l == "max" { // a letter each
		for n, r := range l {
			out += effortColour(l, n).Bold(true).Render(string(r))
		}
		return out
	}
	return effortColour(l, 0).Bold(true).Render(l)
}

// effortColours are the colours of the chosen level, for the themes as in
// agentColours. Those of the dark and the light theme are Claude Code's.
var effortColours = map[string][][5]string{
	"low":    {{"220", "130", "3", "226", "58"}},
	"medium": {{"114", "29", "2", "120", "22"}},
	"high":   {{"153", "63", "6", "153", "18"}},
	"xhigh":  {{"147", "129", "5", "183", "54"}},
	"max":    {{"210", "160", "1", "210", "124"}, {"216", "130", "3", "216", "52"}, {"222", "29", "2", "222", "22"}},
}

func effortColour(level string, letter int) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(lipgloss.Color(ofTheme(effortColours[level][letter])))
}
