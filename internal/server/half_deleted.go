package server

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/store"
)

// finishDeletions ends the deletions of conversations that the last daemon did not
// live to end: the folder was on its way out, and the list may still have the record.
func (s *Server) finishDeletions(ctx context.Context, st store.Store) {
	root := filepath.Join(s.Config.DataDir, "sessions")
	for _, id := range disk.HalfRemoved(root) {
		_, err := st.PurgeSession(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			err = nil
		}
		if err == nil {
			err = disk.FinishRemoving(root, id)
		}
		if err != nil {
			s.Logger.Warn("finish deleting a conversation", "session_id", id, "err", err)
		}
	}
}
