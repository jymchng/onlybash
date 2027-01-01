package tui

// The slider of /effort, as Claude Code draws it: the levels that the model
// takes on a line from faster to smarter, and the ultracode switch beside it.

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/i18n"
)

var effortSliderHint = i18n.Mark("←/→ to adjust · s to use this session only · enter to save · esc to cancel")

type effortSlider struct {
	_             [0]func()
	levels        []string
	sel           int
	ultra, wasOn  bool
	withUltracode bool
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
	v := &effortSlider{wasOn: m.opts.ultracodeOn(), withUltracode: !m.opts.workflowsOff()}
	v.ultra = v.wasOn
	for _, l := range config.EffortLevels {
		if m.opts.SavedEffort.Taken(provider, id, l) == l {
			v.levels = append(v.levels, l)
		}
	}
	if len(v.levels) < 2 {
		return false
	}
	if v.sel = slices.Index(v.levels, firstNonEmptyStr(now.taken, "medium")); v.sel < 0 {
		v.sel = max(0, slices.Index(v.levels, "medium"))
	}
	m.info = &infoSheet{tabs: []string{"Effort"}, effort: v}
	m.menuOpen, m.mentionOpen = false, false
	return true
}

func (m *model) handleEffortKey(msg tea.KeyMsg) {
	v := m.info.effort
	switch key := msg.String(); key {
	case "esc", "ctrl+c", "q":
		m.info = nil
	case "left", "h":
		v.sel = max(0, v.sel-1)
	case "right", "l":
		v.sel = min(len(v.levels)-1, v.sel+1)
	case "home":
		v.sel = 0
	case "end":
		v.sel = len(v.levels) - 1
	case "tab":
		v.ultra = v.withUltracode && !v.ultra
	case "enter", "s":
		m.info = nil
		level := v.levels[v.sel]
		same := level == m.effortFor(m.provider, m.currentModelName()).level
		if v.ultra != v.wasOn {
			word := "off"
			if v.ultra {
				word = "on"
			}
			m.setUltracode(word)
			if same {
				return
			}
		}
		if key == "s" {
			level += " --session"
		}
		m.effortCommand(level)
	}
}

// effortTab draws it in the middle of the window; in a narrow one the switch
// stands below.
func (m *model) effortTab(width int) []string {
	v, st := m.info.effort, m.styles
	names, bar, at := "", "", 0
	for i, l := range v.levels {
		if i > 0 {
			gap := "     "
			if v.levels[i-1] == "xhigh" {
				gap += " "
			}
			names += gap
			at += len(gap)
		}
		names += st.hit(hitMove, i, i == v.sel)
		if i == v.sel {
			mark := at + (len(l)-1)/2
			bar = strings.Repeat("─", mark) + "▲"
			names += st.cyan.Render(l)
		} else {
			names += st.dim.Render(l)
		}
		at += len(l)
	}
	full := at
	bar = st.dim.Render(strings.TrimSuffix(bar, "▲")) + st.cyan.Render("▲") + st.dim.Render(strings.Repeat("─", max(0, full-lipgloss.Width(bar))))
	fast, smart := i18n.T("Faster"), i18n.T("Smarter")
	ends := st.dim.Render(fast + strings.Repeat(" ", max(1, full-lipgloss.Width(fast+smart))) + smart)
	state := st.dim.Render(i18n.T("off"))
	if v.ultra {
		state = st.green.Render(i18n.T("on"))
	}
	toggles := st.hit(hitTab, 0, false)
	side, wide := toggles+"Ultracode  "+state, full
	toggle := i18n.T("tab to toggle")
	beside := v.withUltracode && full+6+lipgloss.Width(toggle)+1 <= width
	if beside {
		wide += 6 + lipgloss.Width(toggle) + 1
	}
	pad := strings.Repeat(" ", max(0, (width-wide)/2))
	out := []string{pad + ends, pad + bar, pad + names}
	if beside {
		out[1] += "      " + side
		out[2] += "      " + toggles + st.dim.Render(toggle)
	} else if v.withUltracode {
		out = append(out, "", pad+side+st.dim.Render(" · "+toggle))
	}
	return out
}
