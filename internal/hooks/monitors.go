package hooks

import (
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Monitor is a plugin's program that runs beside a conversation. It was
// approved with the plugin, and what stops the plugin's hooks stops it.
type Monitor struct {
	*plugins.Monitor
	Plugin string // its id
	hash   string
	verify func() error
}

func (set *Set) addMonitors(p config.PluginHooks, off bool) {
	if off || config.UntrustedRepository(set.dir) {
		return
	}
	for i := range p.Monitors {
		set.Monitors = append(set.Monitors, &Monitor{Monitor: &p.Monitors[i], Plugin: p.ID, hash: p.Hash, verify: p.Verify})
	}
}

// Key tells it from every other monitor, and from its own other versions.
func (m *Monitor) Key() string { return m.Plugin + " " + m.Name + " " + m.hash }

// Request checks the plugin's files again and returns what runs the monitor in
// dir, with the environment of a hook: never the daemon's keys. The caller sets
// what it needs of the output and the time.
func (m *Monitor) Request(dir string, env map[string]string) (sandbox.Executor, sandbox.ExecRequest, error) {
	if err := m.verify(); err != nil {
		return nil, sandbox.ExecRequest{}, err
	}
	allowed := keptEnv()
	for k := range env {
		allowed = append(allowed, k)
	}
	var vars strings.Builder // a shell's own, as the shell would read a value put into the line as code
	for _, k := range slices.Sorted(maps.Keys(m.Vars)) {
		vars.WriteString(k + "='" + strings.ReplaceAll(m.Vars[k], "'", `'\''`) + "'; ")
	}
	return sandbox.NewLocal(sandbox.Policy{Workspace: dir, AllowedEnv: allowed}),
		sandbox.ExecRequest{Command: m.Command, Prelude: vars.String(), Env: env, Bound: true}, nil
}
