package sandbox

import (
	"fmt"

	"github.com/jymchng/onlybash/internal/core"
)

// Limit is one policy field an executor does not enforce.
type Limit struct {
	Name  string `json:"name"` // the agent's field name, e.g. "memory_limit"
	Value string `json:"value"`
}

// String is the limit as a person set it.
func (l Limit) String() string { return fmt.Sprintf("%s %q", l.Name, l.Value) }

// Unenforced lists what p asks for that the plain local executor does not
// enforce. It reports; it never fails a run (PRD-060).
func Unenforced(p Policy) []Limit {
	var out []Limit
	if !p.Network {
		out = append(out, Limit{Name: "network", Value: "false"})
	}
	if p.CPULimit != "" {
		out = append(out, Limit{Name: "cpu_limit", Value: p.CPULimit})
	}
	if p.MemoryLimit != "" {
		out = append(out, Limit{Name: "memory_limit", Value: p.MemoryLimit})
	}
	if p.PidsLimit > 0 {
		out = append(out, Limit{Name: "pids_limit", Value: fmt.Sprint(p.PidsLimit)})
	}
	return out
}

// UnenforcedForAgent lists the resource limits set on an agent itself that
// executor (the backend its runs use) does not enforce. The server's own
// defaults are not the agent's wish, so they are not reported: every local
// run would warn.
func UnenforcedForAgent(executor string, c core.SandboxConfig) []Limit {
	if executor != "" && executor != "local" {
		return nil
	}
	return Unenforced(Policy{Network: true, CPULimit: c.CPULimit, MemoryLimit: c.MemoryLimit, PidsLimit: c.PidsLimit})
}

// Describe says, for status views, what confines the commands of an
// executor and whether they can use the network. mode is the settings'
// sandbox mode; it applies to the local executor.
func Describe(executor, mode string, network bool) (sandbox, net string) {
	net = "off"
	if network {
		net = "on"
	}
	switch {
	case executor == "docker":
		return "docker container", net
	case executor == "none":
		return "no commands run", "off"
	case mode != "" && mode != ModeOff:
		return mode, net
	}
	return "off", "not restricted (local executor)"
}
