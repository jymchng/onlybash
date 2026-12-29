package runtime

import (
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// The file tools run in the server, where the kernel does not limit them as
// it does a sandboxed command. When the run's executor has a sandbox they
// follow its policy (PRD-060), or write could make the hook a command may not.

//go:noinline
func checkHostFile(cfg *Config, abs string, write bool) error {
	if cfg.Restricted {
		if _, _, err := cfg.restrictedFile(abs, write); err != nil {
			return err
		}
	}
	if g, ok := cfg.Executor.(sandbox.FileGuard); ok {
		return g.CheckHostFile(abs, write)
	}
	return nil
}

func readHostFile(cfg *Config, abs string) ([]byte, error) {
	if cfg.Restricted {
		return cfg.readRestricted(abs)
	}
	if g, ok := cfg.Executor.(sandbox.FileGuard); ok {
		return g.ReadHostFile(abs)
	}
	return os.ReadFile(abs)
}

// writeHostFile writes abs, creating missing folders.
func writeHostFile(cfg *Config, abs string, data []byte) error {
	if cfg.Restricted {
		return cfg.writeRestricted(abs, data)
	}
	if g, ok := cfg.Executor.(sandbox.FileGuard); ok {
		return g.WriteHostFile(abs, data)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return errs.Errorf("create parent directories: %w", err)
	}
	return disk.Overwrite(abs, data, 0o644)
}
