package tui

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/i18n"
)

// The reference pulses outward and inward, resting at both ends.
// Measured with 40 ms tmux samples under Claude Code 2.1.346.
var AnimFrames = []string{"·", "✢", "*", "✶", "✻", "✽", "✻", "✶", "*", "✢"}
var frameMillis = [...]int{360, 200, 100, 100, 200, 380, 180, 120, 120, 200}

// tipInterval is how long one tip stays on screen.
const tipInterval = 8 * time.Second

// animTickMsg drives the working-state animation.
type animTickMsg struct{}

// WorkingVerbs are the present-participle labels shown next to the spinner.
// The list mirrors the captured vocabulary; some entries are duplicated so the
// rotation feels varied rather than strictly cyclic.
var WorkingVerbs = []string{
	i18n.Mark("Pondering"), i18n.Mark("Brewing"), i18n.Mark("Noodling"), i18n.Mark("Cogitating"), i18n.Mark("Simmering"),
	i18n.Mark("Marinating"), i18n.Mark("Boondoggling"), i18n.Mark("Orbiting"), i18n.Mark("Clauding"), i18n.Mark("Brewing"),
	i18n.Mark("Mulling"), i18n.Mark("Crunching"), i18n.Mark("Herding"), i18n.Mark("Vibing"), i18n.Mark("Spelunking"),
}

// WorkingTips rotate under the spinner while a turn runs.
var WorkingTips = []string{
	i18n.Mark(`Tip: Say "fan out subagents" to run work in parallel`),
	i18n.Mark("Tip: Press shift+tab to cycle permission modes"),
	i18n.Mark("Tip: Press esc to interrupt the current turn"),
	i18n.Mark("Tip: Type /plan to see a plan before anything changes"),
}

// animTick schedules the next animation frame.
func (m *model) animTick() tea.Cmd {
	d := time.Duration(frameMillis[m.animFrame]) * time.Millisecond
	if m.opts.ReduceMotion || m.opts.ScreenReader != "" {
		d = time.Second // only the time counts on
	}
	return tea.Tick(d, func(time.Time) tea.Msg { return animTickMsg{} })
}

// advanceAnimation advances the pulse and updates the slower tip timer.
func (m *model) advanceAnimation(now time.Time) {
	if m.opts.ReduceMotion || m.opts.ScreenReader != "" {
		return
	}
	// Glyph: advance one step each tick.
	m.animFrame = (m.animFrame + 1) % len(AnimFrames)
	// Tip: rotate on the slow timer.
	if now.Sub(m.tipStart) >= tipInterval {
		m.nextTip()
		m.tipStart = now
	}
}

// nextRotating returns the entry after current, or the first entry when the
// current value is unknown.
func nextRotating(current string, list []string) string {
	for i, v := range list {
		if v == current {
			return list[(i+1)%len(list)]
		}
	}
	return list[0]
}

// spinnerGlyph returns the current animation frame.
func (m *model) spinnerGlyph() string {
	if m.animFrame < 0 || m.animFrame >= len(AnimFrames) {
		return AnimFrames[0]
	}
	return AnimFrames[m.animFrame]
}

func (m *model) animationVisible() bool {
	if m.overlay != nil || m.info != nil || m.question != nil || m.picker != nil || m.memoryPanel != nil || m.skillsPanel != nil || m.pluginPanel != nil || m.autocompact != nil || m.mcpPanel != nil || m.login != nil || m.hooksPanel != nil || m.bg != nil || m.runs != nil || m.rewindPanel != nil || m.diff != nil || m.resumePanel != nil {
		return false
	}
	if e := m.viewedEntry(); e != nil {
		return e.live()
	}
	return m.running || m.compacting
}

// animationDue says that a tick draws the screen again: also for the time of a
// "!" command, which has no spinner.
func (m *model) animationDue() bool {
	return m.animationVisible() || m.shellRunning && m.viewKey == ""
}
