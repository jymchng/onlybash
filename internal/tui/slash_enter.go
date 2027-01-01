package tui

import "slices"

// enterMarked takes the marked row on Enter. A command that is all there is
// in the prompt runs at once: true goes on to submit it. In the middle of a
// prompt only the name is completed.
func (m *model) enterMarked(name string) (submit bool) {
	_, start, end, _ := slashToken(m.input.Value(), m.input.Position())
	whole := start == 0 && end == len([]rune(m.input.Value())) && len(m.pasteHead)+len(m.pasteTail) == 0 && m.menuFilter() != "/"
	val, caret := acceptSlashToken(m.input.Value(), start, end, name, !whole)
	m.editRow(val, caret)
	m.menuOpen = false
	return whole
}

// is reports whether name, with its slash, is the command's own or an alias.
func (c *slashCommand) is(name string) bool {
	return c.Name == name || slices.Contains(c.Aliases, name)
}

// typedInFull reports whether the command that the menu marks stands there
// already, by its name or an alias. Enter then submits, as in Claude Code: it
// runs the command, or sends the prompt that names it. A name typed right in
// front of a word still needs its space.
func (m *model) typedInFull(marked *slashCommand) bool {
	_, after := m.aroundCaret()
	return toSpace(after) == "" && marked.is(m.menuFilter())
}
