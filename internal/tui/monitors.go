package tui

import (
	"fmt"

	"github.com/jymchng/onlybash/internal/core"
)

// monitorStarted says that a plugin's program runs beside the conversation now.
func (m *model) monitorStarted(ev *core.Event) {
	said := fmt.Sprintf("Monitor %q of the plugin %s ", str(ev.Data["description"]), str(ev.Data["plugin"]))
	if why := str(ev.Data["error"]); why != "" {
		said += "did not start: " + why
	} else {
		said += "started · /tasks shows it"
	}
	m.hookNote(said)
}

// stillRunning counts what runs in the background, without the monitors: those
// are no work that somebody waits for.
func (m *model) stillRunning() (n int) {
	for _, s := range m.backgroundShells() {
		if s.Monitor == "" {
			n++
		}
	}
	return n
}
