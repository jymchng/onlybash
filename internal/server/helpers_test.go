package server

import (
	"io"
	"log/slog"
	"os"

	"github.com/jymchng/onlybash/internal/store"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func storeAgentNamed(name string) store.AgentFilter { return store.AgentFilter{Name: name} }
