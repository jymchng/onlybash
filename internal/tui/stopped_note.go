package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/core"
)

// stoppedBlock is what the note after a turn offers to allow, with the others
// of that turn that ctrl+x d goes on to, newest first.
type stoppedBlock struct {
	core.AutoBlock
	before []core.AutoBlock
}

func sameBlock(a, b *core.AutoBlock) bool {
	return a.Tool == b.Tool && a.Detail == b.Detail && a.Dir == b.Dir && a.Agent == b.Agent
}

// blocksBefore are the refusals of this turn that came before b and can still
// be allowed. The same command again is not another one.
func (m *model) blocksBefore(blocks []core.AutoBlock, b *core.AutoBlock) []core.AutoBlock {
	var out []core.AutoBlock
	for i := range blocks {
		o := &blocks[i]
		if o.ID == b.ID || o.At.After(b.At) || !o.At.After(m.started) || !o.Approvable || sameBlock(o, b) || len(commandLines(o.Detail, m.contentWidth()-6)) > 8 ||
			slices.ContainsFunc(out, func(have core.AutoBlock) bool { return sameBlock(&have, o) }) {
			continue
		}
		out = append(out, *o)
	}
	return out
}

// dismissStopped takes the note away and shows the one before it, if any.
// Nothing is allowed and nothing is saved: /permissions still lists it.
func (m *model) dismissStopped() {
	rest := m.stopped.before
	m.chordX, m.stopped = false, nil
	if len(rest) > 0 {
		m.stopped = &stoppedBlock{AutoBlock: rest[0], before: rest[1:]}
	}
}

// keyLines lays out "key to do · key to do" so that no pair is split.
func (m *model) keyLines(keys string, width int) []string {
	var out []string
	line := ""
	for _, k := range strings.Split(keys, " · ") {
		if line != "" && ansi.StringWidth(line+" · "+k) > max(10, width-2) {
			out, line = append(out, "  "+m.styles.dim.Render(line)), ""
		}
		if line != "" {
			line += " · "
		}
		line += k
	}
	return append(out, "  "+m.styles.dim.Render(line))
}
