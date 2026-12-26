package server

// The watch of /ship and /steward (card #437): a wake whose prompt is
// skills.WatchPrompt with the pull request.

import (
	"context"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// watchLife is how long a watch goes on, as in Claude Code.
const watchLife = 7 * 24 * time.Hour

// watching tells a run whether a person typed it, or whether it is a check-in
// of a watch. For that the wake that the daemon keeps counts, not the text:
// anybody can write that.
func (h *scheduler) watching(ctx context.Context, task *core.Task, cfg *runtime.Config) {
	md := task.Metadata
	cfg.ShipTyped = cfg.MCPCommands && md[InteractiveKey] == "true" && md[runtime.UnattendedKey] != "true" // the first is typedHere
	if h == nil || cfg.ShipTyped {
		return
	}
	list, _ := h.mine(ctx)
	for _, s := range list {
		switch {
		case s.SessionID != task.SessionID || s.Reminder != core.ReminderWake || !strings.HasPrefix(s.Prompt, skills.WatchPrompt):
		case s.ID == md[core.MetaSchedule]:
			cfg.CheckIn = s.Prompt == task.Input
		default:
			cfg.Watched = cfg.Watched || s.Status != core.ScheduleEnded
		}
	}
}
