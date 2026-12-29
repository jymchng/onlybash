package store

import (
	"slices"
	"sort"

	"github.com/jymchng/onlybash/internal/core"
)

// keptCheckpoints is how many checkpoints of a task the in-memory store keeps,
// the newest. A run saves one after each call of the model, and all of them
// stayed in memory and in the state file as long as the conversation did (card
// #500). The task's event log names every one.
const keptCheckpoints = 20

// checkpointOrder has the kept checkpoints of each task, oldest first.
type checkpointOrder map[string][]string

// noteCheckpointLocked lists a new checkpoint and drops the task's oldest.
func (m *Memory) noteCheckpointLocked(c *core.Checkpoint) {
	if c.TaskID == "" {
		return
	}
	if m.checkpointsOf == nil {
		m.checkpointsOf = checkpointOrder{}
	}
	ids := m.checkpointsOf[c.TaskID]
	if slices.Contains(ids, c.ID) {
		return // saved again
	}
	ids = append(ids, c.ID)
	for len(ids) > keptCheckpoints {
		delete(m.checkpoints, ids[0])
		ids = ids[1:]
	}
	m.checkpointsOf[c.TaskID] = ids
}

// noteCheckpointsLocked does so for those of a state file, which may be of a
// version that kept all.
func (m *Memory) noteCheckpointsLocked() {
	all := make([]*core.Checkpoint, 0, len(m.checkpoints))
	for _, c := range m.checkpoints {
		all = append(all, c)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].CreatedAt.Equal(all[j].CreatedAt) {
			return all[i].CreatedAt.Before(all[j].CreatedAt)
		}
		return all[i].ID < all[j].ID
	})
	for _, c := range all {
		m.noteCheckpointLocked(c)
	}
}
