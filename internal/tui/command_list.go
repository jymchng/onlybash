package tui

// Command is one of the terminal's commands, for others that list them.
type Command struct {
	Name, Does, Hint string
	Aliases          []string
}

// Commands are all of the terminal's own, in the order of its menu.
func Commands() []Command {
	out := make([]Command, len(slashCommands))
	for i := range slashCommands {
		c := &slashCommands[i]
		out[i] = Command{Name: c.Name, Does: c.Description, Hint: c.Hint, Aliases: c.Aliases}
	}
	return out
}
