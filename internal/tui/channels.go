package tui

import (
	"github.com/jymchng/onlybash/internal/core"
)

// channelStarted says that messages from outside come into the conversation,
// or why they do not (internal/server/channels.go).
func (m *model) channelStarted(ev *core.Event) {
	name := str(ev.Data["name"])
	if why := str(ev.Data["error"]); why != "" {
		m.hookNote("No messages from the channel " + name + ": " + why)
		return
	}
	m.hookNote("Messages from " + name + " come right into this conversation, and the agent acts on them with your permissions")
}
