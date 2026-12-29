package runtime

import (
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/hooks"
)

// A deny rule that a hook made for the conversation holds after a restart; an
// allow rule does not (card #500).
func TestHookDenyOutlivesTheDaemon(t *testing.T) {
	stored := map[string]StrictRules{}
	daemon := func() *Modes {
		m := NewModes()
		m.LoadRules = func(id string) (StrictRules, error) { return stored[id], nil }
		m.KeepRules = func(id string, r StrictRules) error { stored[id] = r; return nil }
		return m
	}
	add := func(m *Modes, behavior, tool string) {
		cfg := &Config{Modes: m, Rules: &PermissionRules{byHooks: m.hookRules("ses")}}
		(&EngineImpl{}).hookRuleUpdate(cfg, &hooks.Update{Type: "addRules", Behavior: behavior, Destination: "session", Rules: []hooks.UpdateRule{{Tool: tool}}})
	}
	first := daemon()
	add(first, "deny", "WebFetch")
	add(first, "ask", "Edit")
	add(first, "allow", "Bash")
	after := daemon().hookRules("ses")
	if !slices.Equal(after.list("deny"), []string{"WebFetch"}) || !slices.Equal(after.list("ask"), []string{"Edit"}) || len(after.list("allow")) != 0 {
		t.Errorf("deny %v, ask %v, allow %v", after.list("deny"), after.list("ask"), after.list("allow"))
	}
}
