package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/i18n"
)

// stateWords are the states of tasks, shells, runs and reminders, and the
// kinds of background work, as a person
// reads them. The code compares the states themselves, never these.
var stateWords = map[string]string{
	"active": i18n.Mark("active"), "cancelled": i18n.Mark("cancelled"), "completed": i18n.Mark("completed"),
	"created": i18n.Mark("created"), "exited": i18n.Mark("exited"), "failed": i18n.Mark("failed"),
	"killed": i18n.Mark("killed"), "paused": i18n.Mark("paused"), "pending": i18n.Mark("pending"),
	"queued": i18n.Mark("queued"), "running": i18n.Mark("running"), "stopped": i18n.Mark("stopped"),
	"waiting_approval": i18n.Mark("waiting_approval"),
	bgReminder:         i18n.Mark("reminder"), bgLoop: i18n.Mark("loop"), bgGoal: i18n.Mark("goal"), bgCopy: i18n.Mark("copy"),
}

func stateWord(state string) string {
	state = strings.ToLower(state)
	if word := stateWords[state]; word != "" {
		return i18n.Look(word)
	}
	return state
}

// padCells fills text with spaces to n cells.
func padCells(text string, n int) string {
	return text + strings.Repeat(" ", max(0, n-lipgloss.Width(text)))
}
