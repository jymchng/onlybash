package tui

// How far a notch of the mouse wheel goes: ONLYBASH_SCROLL_SPEED, and
// /scroll-speed, which writes it.

import (
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
)

var speedSliderHint = i18n.Mark("←/→ to adjust · the wheel tries it · r to reset · enter to save · esc to cancel")

// scrollSpeeds are the stops of the slider; the variable takes any up to 20.
var scrollSpeeds = []float64{0.25, 0.5, 0.75, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}

type speedSlider struct{ sel int }

// readSpeed is the lines a notch that text asks for.
func readSpeed(text string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	return v, err == nil && v > 0 && v <= 20
}

// scrollSpeed is what counts now: the slider's, else the variable's.
func (m *model) scrollSpeed() float64 {
	if m.info != nil && m.info.speed != nil {
		return scrollSpeeds[m.info.speed.sel]
	}
	if v, ok := readSpeed(envvar.Get(envvar.ScrollSpeed)); ok {
		return v
	}
	return scrollLines
}

// wheelLines is how many lines this notch moves; a part of a line waits for
// the next one.
func (m *model) wheelLines() int {
	c := m.clicked()
	lines, rest := math.Modf(c.notch + m.scrollSpeed()*m.acceleration())
	c.notch = rest
	return int(lines)
}

func speedWords(v float64) string {
	words := i18n.F("%s lines a notch", strconv.FormatFloat(v, 'f', -1, 64))
	switch v {
	case 1:
		words = i18n.T("1 line a notch")
	case scrollLines:
		words += i18n.T(" (default)")
	}
	return words
}

// scrollSpeedCommand is /scroll-speed [lines|default].
func (m *model) scrollSpeedCommand(args string) {
	switch v, ok := readSpeed(args); {
	case args == "default":
		m.saveSpeed(scrollLines)
	case ok:
		m.saveSpeed(v)
	case args != "":
		m.sessionReply("/scroll-speed", i18n.T("Give a number above 0 up to 20, or default"), true)
	case m.opts.ScreenReader != "":
		m.sessionReply("/scroll-speed", i18n.F("%s. /scroll-speed <number> changes it.", speedWords(m.scrollSpeed())), false)
	default:
		now, near := m.scrollSpeed(), 0
		for i, s := range scrollSpeeds {
			if math.Abs(s-now) < math.Abs(scrollSpeeds[near]-now) {
				near = i
			}
		}
		m.info = &infoSheet{tabs: []string{i18n.Mark("Scroll speed")}, speed: &speedSlider{near}}
		m.menuOpen, m.mentionOpen = false, false
	}
}

func (m *model) saveSpeed(v float64) {
	value := strconv.FormatFloat(v, 'f', -1, 64)
	if v == scrollLines {
		value = "" // it removes the key
	}
	err := config.SetSetting("env."+envvar.ScrollSpeed, value)
	if err == nil {
		err = os.Setenv(envvar.ScrollSpeed, value)
	}
	if err != nil {
		m.sessionReply("/scroll-speed", m.errText(err, "/scroll-speed"), true)
		return
	}
	m.clicked().notch = 0
	m.sessionReply("/scroll-speed", i18n.T("The mouse wheel scrolls ")+speedWords(v), false)
}

func (m *model) handleSpeedKey(msg tea.KeyMsg) {
	v := m.info.speed
	switch msg.String() {
	case "esc", "ctrl+c", "q":
		m.info = nil
	case "left", "h":
		v.sel = max(0, v.sel-1)
	case "right", "l":
		v.sel = min(len(scrollSpeeds)-1, v.sel+1)
	case "home":
		v.sel = 0
	case "end":
		v.sel = len(scrollSpeeds) - 1
	case "r":
		v.sel = slices.Index(scrollSpeeds, scrollLines)
	case "enter":
		m.info = nil
		m.saveSpeed(scrollSpeeds[v.sel])
	}
}

func (m *model) speedTab() []string {
	st, sel := m.styles, m.info.speed.sel
	bar := st.dim.Render(strings.Repeat("──", sel)) + st.cyan.Render("▲") + st.dim.Render(strings.Repeat("──", len(scrollSpeeds)-1-sel))
	slow, fast := i18n.T("Slower"), i18n.T("Faster")
	return []string{
		st.dim.Render(slow + strings.Repeat(" ", max(1, 2*len(scrollSpeeds)-1-lipgloss.Width(slow+fast))) + fast),
		bar, "", speedWords(scrollSpeeds[sel]),
	}
}
