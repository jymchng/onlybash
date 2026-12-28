package runtime

import (
	"context"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// The question about a command offers auto mode where Claude Code does: in
// manual and accept-edits mode, when auto mode may be used.
func TestSwitchToAutoFromAQuestion(t *testing.T) {
	const script = "python3 - <<'EOF'\nopen('a.txt', 'w').write('x')\nEOF"
	e := &EngineImpl{}
	for name, c := range map[string]struct {
		set  func(*Config)
		want bool
	}{
		"manual":         {func(*Config) {}, true},
		"accept edits":   {func(c *Config) { c.Execution.PermissionMode = core.PermAcceptEdits }, true},
		"auto forbidden": {func(c *Config) { c.NoAuto = true }, false},
		"no judge":       {func(c *Config) { c.Judge = nil }, false},
		"a subagent":     {func(c *Config) { c.Task.ParentTaskID = "p" }, false},
	} {
		cfg, _, asked := asking(t, switchToAuto)
		cfg.Judge = &Judge{Conversation: "s"}
		c.set(cfg)
		r := e.permit(context.Background(), cfg, permExec, "bash", script, false)
		if len(*asked) != 1 {
			t.Fatalf("%s: asked %d times", name, len(*asked))
		}
		if ran, mode := r == nil, permissionMode(cfg); ran != c.want || (mode == core.PermAuto) != c.want {
			t.Errorf("%s: ran %v, mode %s", name, ran, mode)
		}
	}
	// An edit's question has its own way: allow all edits.
	cfg, _, asked := asking(t, switchToAuto)
	cfg.Judge = &Judge{Conversation: "s"}
	e.permit(context.Background(), cfg, permEdit, "write", "a.txt", false)
	if n := len((*asked)[0].Options); n != 3 {
		t.Errorf("an edit's question has %d options", n)
	}
}
