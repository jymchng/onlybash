package tui

// The /autocompact sheet, after Claude Code's "Auto-compact window" slider
// (research/claude-code-agent-ux/screenshots/cc-39-autocompact.*): ←/→ move a
// ▲ along auto · 100k … 1m, enter saves, esc leaves the setting unchanged.

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
)

// autocompactStops are the slider positions; 0 is "auto" (no saved
// threshold: OnlyBash's default).
var autocompactStops = []int{0, 100_000, 200_000, 300_000, 400_000, 500_000, 600_000, 700_000, 800_000, 900_000, 1_000_000}

// autocompactSheet is the open /autocompact slider.
type autocompactSheet struct {
	sel int // index into autocompactStops
	// The saved state when the sheet opened.
	enabled     bool
	tokens      int  // the saved threshold, 0 for auto
	envOverride bool // ONLYBASH_AUTOCOMPACT_TOKENS decides instead
	status      string
}

// openAutocompactSheet reads the saved setting and opens the slider on it.
func (m *model) openAutocompactSheet() {
	enabled, _, env := config.AutoCompactSettings()
	tokens := 0 // auto unless a threshold is saved
	if n := config.AutoCompactWindow(m.opts.Model); enabled && !env && n != config.DefaultAutoCompactTokens {
		tokens = n
	}
	s := &autocompactSheet{enabled: enabled, tokens: tokens, envOverride: env}
	// Start on the saved stop, or the nearest one for a custom value.
	for i, v := range autocompactStops {
		if v == tokens || (tokens > 0 && i > 0 && v <= tokens) {
			s.sel = i
		}
	}
	m.autocompact = s
	m.panelFocus = false
}

// handleAutocompactKey drives the slider.
func (m *model) handleAutocompactKey(msg tea.KeyMsg) tea.Cmd {
	s := m.autocompact
	switch msg.Type {
	case tea.KeyLeft:
		if s.sel > 0 {
			s.sel--
		}
	case tea.KeyRight:
		if s.sel < len(autocompactStops)-1 {
			s.sel++
		}
	case tea.KeyHome:
		s.sel = 0
	case tea.KeyEnd:
		s.sel = len(autocompactStops) - 1
	case tea.KeyEsc:
		m.autocompact = nil
		m.history = append(m.history, m.styles.dim.Render("  ⎿  "+i18n.F(
			"Auto-compact window for %s unchanged: %s", m.modelLabel(), autocompactSummary(s.enabled, s.tokens)))+"\n\n")
	case tea.KeyEnter:
		tokens := autocompactStops[s.sel]
		err := config.SaveAutoCompactWindow(m.opts.Model, tokens)
		if err == nil {
			// Choosing a window means wanting compaction.
			err = config.SetSetting("autoCompact", "true")
		}
		if err != nil {
			s.status = i18n.T("Not saved. ") + m.errText(err, i18n.T("press enter."))
			return nil
		}
		m.autocompact = nil
		m.history = append(m.history, m.styles.dim.Render("  ⎿  "+i18n.F(
			"Auto-compact window for %s set to %s", m.modelLabel(), autocompactSummary(true, tokens)))+"\n\n")
	}
	return nil
}

// modelLabel names the session's model for the sheet's messages.
func (m *model) modelLabel() string { return firstNonEmptyStr(m.opts.Model, i18n.T("this model")) }

// autocompactSummary describes a setting: "400k tokens (default)",
// "300k tokens", or "off".
func autocompactSummary(enabled bool, tokens int) string {
	if !enabled {
		return i18n.T("off")
	}
	if tokens <= 0 {
		return i18n.F("%s tokens (default)", windowLabel(config.DefaultAutoCompactTokens))
	}
	return i18n.F("%s tokens", windowLabel(tokens))
}

// windowLabel writes a window size the way the reference does: 100k, 1m.
func windowLabel(n int) string {
	switch {
	case n >= 1_000_000 && n%1_000_000 == 0:
		return fmt.Sprintf("%dm", n/1_000_000)
	case n >= 1000 && n%1000 == 0:
		return fmt.Sprintf("%dk", n/1000)
	}
	return humanTokens(int64(n))
}

// stopLabel is a stop's label centred in four cells like the reference
// ("auto", "100k", " 1m ").
func stopLabel(v int) string {
	l := "auto"
	if v > 0 {
		l = windowLabel(v)
	}
	pad := max(0, 4-len(l))
	return strings.Repeat(" ", pad/2) + l + strings.Repeat(" ", pad-pad/2)
}

// renderAutocompactSheet draws the slider in place of the prompt box.
func (m *model) renderAutocompactSheet(width int) string {
	st := m.styles
	if width <= 0 {
		width = 80
	}
	s := m.autocompact
	pick := st.goal.lipgloss().Bold(true)
	if st.plain {
		pick = lipgloss.NewStyle()
	}
	wrap := func(text string) string {
		lines := strings.Split(lipgloss.NewStyle().Width(max(20, width-4)).Render(text), "\n")
		for i := range lines {
			lines[i] = strings.TrimRight(lines[i], " ")
		}
		return strings.Join(lines, "\n")
	}
	indent := func(block string) string {
		return "  " + strings.ReplaceAll(block, "\n", "\n  ") + "\n"
	}

	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n")
	b.WriteString("  " + st.bold.Render(i18n.T("Auto-compact window")) + "\n")
	b.WriteString(indent(st.dim.Render(wrap(i18n.F("Current setting for %s: %s",
		m.modelLabel(), autocompactSummary(s.enabled, s.tokens))))))
	b.WriteString("\n")
	b.WriteString(indent(wrap(i18n.T("Auto-compact summarises the conversation as its context nears this size, so the next turn starts from the summary instead of the full history."))))
	b.WriteString("\n")
	b.WriteString(indent(wrap(i18n.F("The auto setting uses OnlyBash's default of %s tokens and is %s. You can override it below.",
		windowLabel(config.DefaultAutoCompactTokens), st.bold.Render(i18n.T("recommended"))))))
	if !s.enabled {
		b.WriteString(indent(st.yellow.Render(wrap(i18n.T("Auto-compact is off; applying a window turns it on.")))))
	}
	if s.envOverride {
		b.WriteString(indent(st.yellow.Render(wrap(i18n.T("ONLYBASH_AUTOCOMPACT_TOKENS is set and overrides this setting.")))))
	}
	b.WriteString("\n")

	value := "auto"
	if v := autocompactStops[s.sel]; v > 0 {
		value = i18n.F("%s tokens", windowLabel(v))
	}
	b.WriteString("  " + i18n.T("Window: ") + pick.Render(value) + "\n")

	// The track: ▲ under the second cell of the selected label. In a narrow
	// window it goes on in a second row.
	for i := 0; i < len(autocompactStops); {
		var labels []string
		cells, markAt := 0, -1
		for ; i < len(autocompactStops); i++ {
			l := stopLabel(autocompactStops[i])
			if len(labels) > 0 && 2+cells+len(l) > width {
				break
			}
			hit := st.hit(hitMove, i, i == s.sel)
			if i == s.sel {
				markAt = cells + 1
				labels = append(labels, hit+pick.Render(l))
			} else {
				labels = append(labels, hit+st.dim.Render(l))
			}
			cells += len(l) + 2
		}
		track := st.dim.Render(strings.Repeat("─", max(0, cells-3)))
		if markAt >= 0 {
			track = st.dim.Render(strings.Repeat("─", markAt)) + st.bold.Render("▲") +
				st.dim.Render(strings.Repeat("─", max(0, cells-3-markAt-1)))
		}
		b.WriteString("  " + track + "\n  " + strings.Join(labels, "  ") + "\n")
	}
	b.WriteString("\n")
	if s.status != "" {
		b.WriteString(errorRows(st, s.status, width))
	}
	b.WriteString("  " + st.dim.Render(i18n.T("←/→ to adjust · enter to apply · esc to cancel")) + "\n")
	return b.String()
}
