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
	"needs-approval":   i18n.Mark("needs-approval"), "connected": i18n.Mark("connected"), "disabled": i18n.Mark("disabled"),
	"blocked": i18n.Mark("blocked"), "idle": i18n.Mark("idle"), "starting": i18n.Mark("starting"),
	bgReminder: i18n.Mark("reminder"), bgLoop: i18n.Mark("loop"), bgGoal: i18n.Mark("goal"), bgCopy: i18n.Mark("copy"),
}

func stateWord(state string) string {
	state = strings.ToLower(state)
	if word := stateWords[state]; word != "" {
		return i18n.Look(word)
	}
	return state
}

// What the state of a hooks file is called in internal/hooks (StatusText).
var _ = []string{
	i18n.Mark("approved"), i18n.Mark("denied"), i18n.Mark("needs approval"), i18n.Mark("changed, needs approval again"),
	i18n.Mark("off: the managed settings do not set enableHooks"), i18n.Mark("off: disableAllHooks, allowManagedHooksOnly or strictPluginOnlyCustomization"),
	i18n.Mark("approved; waits for `onlybash trust`, as the file is a project's"), i18n.Mark("cannot be checked"),
}

// padCells fills text with spaces to n cells.
func padCells(text string, n int) string {
	return text + strings.Repeat(" ", max(0, n-lipgloss.Width(text)))
}
