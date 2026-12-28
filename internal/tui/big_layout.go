package tui

// An entry of hundreds of kilobytes, such as an answer of 100,000 lines, takes
// long to lay out for a new width. That happens beside the program, so that
// keys are answered meanwhile (card #480); until then it stands as it was.

import tea "github.com/charmbracelet/bubbletea"

// bigEntry is the size from which on an entry is laid out beside the program.
const bigEntry = 256 << 10

// bigLaidMsg is such an entry for the width it was asked for.
type bigLaidMsg struct {
	_     [0]func()
	rc    *renderCache
	i     int
	entry cachedEntry
}

// waits reports whether an entry can be shown as it is until its layout for
// the new width comes.
func (ce *cachedEntry) waits() bool {
	return !ce.dynamic && ce.lines != nil && len(ce.raw) >= bigEntry
}

// layoutBig starts the next layout of a big entry, one at a time in each
// cache: many sizes in a row do not each cost one.
func (m *model) layoutBig() tea.Cmd {
	for _, rc := range m.caches() {
		if rc == nil || rc.away {
			continue
		}
		for i := len(rc.entries) - 1; i >= 0; i-- {
			ce := &rc.entries[i]
			if ce.width == rc.width || !ce.waits() {
				continue
			}
			rc.away = true
			raw, width := ce.raw, rc.width
			return func() tea.Msg { return bigLaidMsg{rc: rc, i: i, entry: newCachedEntry(raw, false, width)} }
		}
	}
	return nil
}

// bigLaid takes the layout, if it is still the one that is wanted.
func (m *model) bigLaid(msg bigLaidMsg) tea.Cmd {
	rc := msg.rc
	rc.away = false
	if msg.i < len(rc.entries) && msg.entry.width == rc.width && rc.entries[msg.i].raw == msg.entry.raw {
		p, held := m.topPlace()
		rc.entries[msg.i] = msg.entry
		rc.touched = min(rc.touched, msg.i)
		rc.laid++
		if held {
			m.scrollToPlace(p)
		}
	}
	return m.layoutBig()
}
