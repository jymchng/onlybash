package tui

import (
	"fmt"
	"sort"
	"strings"
)

func (m *model) shortcutGuide(width int) string {
	return m.keyGrid(width, []string{"! for shell mode", "/ for commands", "ctrl+f to search", "ctrl+r to search history", "ctrl+g to edit in $EDITOR", "ctrl+v to paste images", "← for agents", "shift+tab to cycle modes", "ctrl+s to stash prompt", "ctrl+o for the transcript", "ctrl+x a to view latest agent", "ctrl+x f to open a path", "ctrl+x d to dismiss a blocked note", "ctrl+t to toggle tasks", "alt+p or /model for models", "alt+t or /config for thinking", "shift+↑/↓ or /effort for effort", "ctrl+_ to undo", "esc esc to clear or /rewind", "esc to interrupt", "ctrl+x ctrl+s to send queued input", "ctrl+x enter to send after the turn", "? to toggle shortcuts"})
}

// shortened keeps the first rows of a list in a low window: the prompt that it
// stands under must stay in view.
func shortened(list string, rows int, st *styles) string {
	lines := strings.SplitAfter(strings.TrimSuffix(list, "\n"), "\n")
	if rows = max(1, rows); len(lines) <= rows {
		return list
	}
	return strings.Join(lines[:rows-1], "") + st.dim.Render("  … all of them: /help") + "\n"
}

// keyGrid lists keys in as many columns as fit.
func (m *model) keyGrid(width int, keys []string) string {
	var b textBuilder
	cols := min(3, max(1, width/34))
	cell := max(1, (width-2)/cols)
	rows := (len(keys) + cols - 1) / cols
	for r := 0; r < rows; r++ {
		line := "  "
		for c := 0; c < cols; c++ {
			i := r + c*rows
			if i < len(keys) {
				line += fmt.Sprintf("%-*s", cell, fitWidth(keys[i], max(1, cell-1)))
			}
		}
		b.WriteString(m.styles.dim.Render(strings.TrimRight(line, " ")) + "\n")
	}
	return b.String()
}

func (m *model) helpCommands() []slashCommand {
	var commands []slashCommand
	switch m.info.tab {
	case 1:
		commands = append(commands, slashCommandsWith(m.currentModelName())...)
	case 2:
		commands = append(commands, m.skillCmds...)
	}
	sort.SliceStable(commands, func(i, j int) bool { return commands[i].Name < commands[j].Name })
	return commands
}

func (m *model) renderHelpSheet(width int) string {
	s, st := m.info, m.styles
	var b textBuilder
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n  " + st.bold.Render("Help") + "  ")
	for i, t := range s.tabs {
		b.WriteString(tabLabel(st, t, i == s.tab) + " ")
	}
	b.WriteString("\n\n")
	hint := "←/→ to switch · esc to close"
	commands := m.helpCommands()
	switch {
	case s.tab == 0:
		b.WriteString("  " + wrapPrompt("OnlyBash works in your project and runs commands with your permission.", width) + "\n\n  " + st.bold.Render("Shortcuts") + "\n")
		b.WriteString(m.shortcutGuide(width))
	case len(commands) == 0:
		b.WriteString("  No custom commands yet\n  " + wrapPrompt("Add a SKILL.md file in .onlybash/skills/<name>/", width) + "\n")
	default:
		hint = "↑/↓ to navigate · " + hint
		room := max(1, m.height-12)
		sel := min(s.scroll, len(commands)-1)
		start := max(0, sel-room+1)
		end := min(len(commands), start+room)
		for i := start; i < end; i++ {
			cmd := commands[i]
			prefix := "    "
			if i == sel {
				prefix = "  ❯ "
			}
			nameWidth := min(26, max(8, width/3))
			line := fmt.Sprintf("%-*s  %s", nameWidth, fitWidth(cmd.Name, nameWidth), cmd.Description)
			b.WriteString(st.hit(hitMove, i, i == sel) + prefix + fitWidth(line, max(1, width-4)) + "\n")
		}
		if end < len(commands) {
			fmt.Fprintf(&b, "    ↓ %d more\n", len(commands)-end)
		}
	}
	b.WriteString("\n  " + st.dim.Render(fitWidth("For more help: https://github.com/jymchng/onlybash/tree/main/docs", max(1, width-2))) + "\n\n  " + st.dim.Render(hint) + "\n")
	return b.String()
}
