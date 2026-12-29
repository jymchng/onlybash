package tui

import (
	"context"
	"strings"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/memory"
)

// addNotes lists the learned notes below their index.
func (p *memorySheet) addNotes() {
	p.kept, p.keptAt = p.notes.List(), len(p.files)
	for _, x := range p.kept {
		var about []string
		for _, s := range []string{x.Kind, strings.SplitN(x.Time, "T", 2)[0], x.About} {
			if s != "" {
				about = append(about, s)
			}
		}
		p.about[len(p.files)] = strings.Join(about, " · ")
		f := p.notes.At(x.Name + ".md")
		f.Scope = "Note"
		p.files = append(p.files, f)
	}
}

// note is the selected learned note, or nil.
func (p *memorySheet) note() *memory.Note {
	if i := p.selected - 1 - p.keptAt; !p.toggleFocused && i >= 0 && i < len(p.kept) {
		return p.kept[i]
	}
	return nil
}

// deleteKey deletes the selected note when d is typed twice. It reports
// whether the key is used up.
func (p *memorySheet) deleteKey(m *model, key string) bool {
	x, asked := p.note(), p.deleting == p.selected
	p.deleting = 0
	if key != "d" && key != "delete" || x == nil {
		return asked && x != nil && key == "esc"
	}
	if !asked {
		p.deleting, p.problem = p.selected, ""
		return true
	}
	// The one that is there now: what the person saw is its name.
	now, err := p.notes.Note(x.Name)
	if now == nil {
		now = x // gone: its line in the index is left
	}
	if err == nil {
		err = p.notes.Delete(context.Background(), x.Name, now.Version)
	}
	if err != nil {
		p.problem = i18n.T("Not deleted. ") + m.errText(err, "")
		return true
	}
	selected := p.selected
	m.openMemory()
	m.memoryPanel.selected = min(selected, m.memoryPanel.rows())
	return true
}

func (p *memorySheet) noteHint() string {
	switch x := p.note(); {
	case x == nil:
		return ""
	case p.deleting == p.selected:
		return i18n.T("d again deletes this note and its line in MEMORY.md · esc keep it")
	}
	return i18n.T("↑/↓ choose · enter open · d delete · tab auto-memory · esc close")
}
