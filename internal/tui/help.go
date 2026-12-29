package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/i18n"
)

func (m *model) shortcutGuide(width int) string {
	return m.keyGrid(width, []string{
		i18n.T("! for shell mode"),
		i18n.T("/ for commands"),
		i18n.T("ctrl+f to search"),
		i18n.T("ctrl+r to search history"),
		i18n.T("ctrl+g to edit in $EDITOR"),
		i18n.T("ctrl+v to paste images"),
		i18n.T("← for agents"),
		i18n.T("shift+tab to cycle modes"),
		i18n.T("ctrl+s to stash prompt"),
		i18n.T("ctrl+o for the transcript"),
		i18n.T("ctrl+x a to view latest agent"),
		i18n.T("ctrl+x f to open a path"),
		i18n.T("ctrl+x d to dismiss a blocked note"),
		i18n.T("ctrl+t to toggle tasks"),
		i18n.T("alt+p or /model for models"),
		i18n.T("alt+t or /config for thinking"),
		i18n.T("shift+↑/↓ or /effort for effort"),
		i18n.T("ctrl+_ to undo"),
		i18n.T("esc esc to clear or /rewind"),
		i18n.T("esc to interrupt"),
		i18n.T("ctrl+x ctrl+s to send queued input"),
		i18n.T("ctrl+x enter to send after the turn"),
		i18n.T("? to toggle shortcuts"),
	})
}

// shortened keeps the first rows of a list in a low window: the prompt that it
// stands under must stay in view.
func shortened(list string, rows int, st *styles) string {
	lines := strings.SplitAfter(strings.TrimSuffix(list, "\n"), "\n")
	if rows = max(1, rows); len(lines) <= rows {
		return list
	}
	return strings.Join(lines[:rows-1], "") + st.dim.Render(i18n.T("  … all of them: /help")) + "\n"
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
				key := fitWidth(keys[i], max(1, cell-1))
				line += key + strings.Repeat(" ", max(0, cell-lipgloss.Width(key)))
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
	b.WriteString(st.dim.Render(strings.Repeat("▔", width)) + "\n  " + st.bold.Render(i18n.T("Help")) + "  ")
	for i, t := range s.tabs {
		b.WriteString(tabLabel(st, i18n.Look(t), i == s.tab) + " ")
	}
	b.WriteString("\n\n")
	hint := i18n.T("←/→ to switch · esc to close")
	commands := m.helpCommands()
	switch {
	case s.tab == 0:
		b.WriteString("  " + wrapPrompt(i18n.T("OnlyBash works in your project and runs commands with your permission."), width) + "\n\n  " + st.bold.Render(i18n.T("Shortcuts")) + "\n")
		b.WriteString(m.shortcutGuide(width))
	case len(commands) == 0:
		b.WriteString("  " + i18n.T("No custom commands yet") + "\n  " + wrapPrompt(i18n.T("Add a SKILL.md file in .onlybash/skills/<name>/"), width) + "\n")
	default:
		hint = i18n.T("↑/↓ to navigate · ") + hint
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
			b.WriteString(i18n.F("    ↓ %d more", len(commands)-end) + "\n")
		}
	}
	b.WriteString("\n  " + st.dim.Render(fitWidth(i18n.F("For more help: %s", "https://github.com/jymchng/onlybash/tree/main/docs"), max(1, width-2))) + "\n\n  " + st.dim.Render(hint) + "\n")
	return b.String()
}
