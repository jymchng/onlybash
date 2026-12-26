package runtime

import (
	"path/filepath"

	"github.com/jymchng/onlybash/internal/pin"
)

// beside refuses what a copy made with /fork would change in the folder of the
// conversation it came from, until it is in a worktree (Config.OwnTree): an
// edit, or a command that plainly writes a file there. What cannot be told
// from the text is not refused.
func (cfg *Config) beside(class permClass, detail string) *toolResult {
	if cfg.OwnTree == "" || cfg.Apart != nil {
		return nil
	}
	var paths []string
	switch class {
	case permEdit:
		p := detail
		if !filepath.IsAbs(p) {
			p = filepath.Join(cfg.Workspace, p)
		}
		paths = []string{p}
	case permExec:
		for _, w := range commandWrites(detail, cfg.Workspace, written) {
			paths = append(paths, w.paths...)
		}
	}
	for _, p := range paths {
		if within(pin.Resolved(cfg.Workspace), resolvedFar(p)) {
			r := errorResult("Nothing was done: this conversation is a copy, and the other one works in this folder (%s). Call enter_worktree first, and make the change in the worktree. The user can turn this off with \"worktree\": {\"bgIsolation\": \"none\"} in the settings.", p)
			r.refused = true
			return &r
		}
	}
	return nil
}
