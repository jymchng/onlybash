package tui

import "slices"

// is reports whether name, with its slash, is the command's own or an alias.
func (c *slashCommand) is(name string) bool {
	return c.Name == name || slices.Contains(c.Aliases, name)
}

// typedInFull reports whether the command that the menu marks stands there
// already, by its name or an alias. Enter then submits, as in Claude Code: it
// runs the command, or sends the prompt that names it. A part of a name and a
// command that the arrows chose instead are completed.
func (m *model) typedInFull(marked *slashCommand) bool { return marked.is(m.menuFilter()) }

// exactFirst moves the command called name to the front: it is the one meant,
// also when others have the name in theirs (/compact, /autocompact).
func exactFirst(list []slashCommand, name string) []slashCommand {
	i := slices.IndexFunc(list, func(c slashCommand) bool { return c.Name == name })
	if i < 0 {
		i = slices.IndexFunc(list, func(c slashCommand) bool { return c.is(name) })
	}
	if i > 0 {
		c := list[i]
		copy(list[1:i+1], list[:i])
		list[0] = c
	}
	return list
}
