package server

import (
	"context"
	"log/slog"

	"github.com/jymchng/onlybash/internal/core"
)

// adopt takes over the schedules that were made when this computer had another
// name: people rename theirs, and some systems do it with every network. The
// state file is one person's on one computer, so all in it are theirs; a
// database can hold those of other machines (card #489).
func (h *scheduler) adopt(ctx context.Context) {
	if h.srv.Config == nil || h.srv.Config.DBURL != "" {
		return
	}
	all, err := h.srv.Store.ListSchedules(ctx)
	if err != nil {
		return // the first tick says so
	}
	for _, s := range all {
		if s.MachineID == h.machine() {
			continue
		}
		slog.Info("schedule: this computer has a new name", "schedule_id", s.ID, "name", s.Name, "was", s.MachineID, "is", h.machine())
		h.amend(ctx, s, func(c *core.Schedule) bool {
			c.MachineID = h.machine()
			return true
		})
	}
}
