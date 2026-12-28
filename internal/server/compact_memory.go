package server

import (
	"context"
	"log/slog"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/runtime"
)

// instructionFiles are the instruction files that the session's last task ran
// with, for a /compact between two turns.
func (s *Server) instructionFiles(ctx context.Context, last *core.Task) []memory.Loaded {
	if last == nil || s.ext == nil || !s.ext.localProjects || !customized(last) {
		return nil
	}
	dir := s.ext.projectDir(last.Metadata[ProjectDirKey])
	if dir == "" {
		return nil
	}
	files, err := runtime.ProjectInstructions(ctx, dir, settingSources(last), memory.Index{})
	if err != nil {
		slog.Warn("read the instruction files for /compact", "err", err)
	}
	return files
}
