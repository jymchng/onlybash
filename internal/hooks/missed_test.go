package hooks

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// An administrator's hook that gave no answer, while the run goes on, is
// said; one that only failed is not, and a person's own never.
func TestMissedManagedHook(t *testing.T) {
	for name, c := range map[string]struct {
		command, more, why string
	}{
		"is not there": {"no-such-program-here", "", "could not be started (exit code 127)"},
		"too slow":     {"exec sleep 20", `,"timeout":1`, "took longer than 1s"},
		"no JSON":      {`echo '{"decision":'`, "", "answered with JSON that cannot be used"},
		"fails":        {"exit 1", "", ""},
		"well":         {"true", "", ""},
	} {
		w := newWorld(t)
		if err := os.MkdirAll(w.project, 0o755); err != nil {
			t.Fatal(err)
		}
		text := strings.TrimSuffix(hook(PreToolUse, "", command(c.command)+c.more), "}") + `,"enableHooks":true}`
		w.write(filepath.Join(w.home, "etc/managed.json"), text)
		if got := w.source(config.ScopeManaged); got.Status != StatusApproved {
			t.Fatalf("%s: %+v in %s", name, got, text)
		}
		l := new(log)
		NewRunner(Load(w.project, nil), w.project, nil).Run(context.Background(), bashRequest(PreToolUse, "git push"), l.emit)
		why := ""
		if i := slices.Index(l.kinds, "hook.missed"); i >= 0 {
			why, _ = l.events[i]["why"].(string)
		}
		if why != c.why {
			t.Errorf("%s: %q, want %q (%v)", name, why, c.why, l.events)
		}
	}
}
