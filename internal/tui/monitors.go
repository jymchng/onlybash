package tui

import (
	"fmt"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
)

// monitorStarted says that a plugin's program runs beside the conversation now.
func (m *model) monitorStarted(ev *core.Event) {
	name, plugin := str(ev.Data["description"]), str(ev.Data["plugin"])
	said := i18n.F("Monitor %q of the plugin %s started · /tasks shows it", name, plugin)
	if why := str(ev.Data["error"]); why != "" {
		said = i18n.F("Monitor %q of the plugin %s did not start: %s", name, plugin, why)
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
