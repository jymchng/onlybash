package hooks

import (
	"fmt"
	"maps"
	"slices"

	"github.com/jymchng/onlybash/internal/config"
)

// StatusText is a status as a person reads it.
func (s Status) StatusText() string {
	switch s {
	case StatusUnapproved:
		return "needs approval"
	case StatusChanged:
		return "changed, needs approval again"
	case StatusNotEnabled:
		return "off: the managed settings do not set enableHooks"
	case StatusDisabled:
		return "off: disableAllHooks or allowManagedHooksOnly"
	case StatusUnreadable:
		return "cannot be checked"
	}
	return string(s)
}

// Describe writes everything a person needs to decide about src: each
// hook's whole command and the files its approval pins. Text from the file
// has its control characters escaped (Printable), so it cannot hide any of
// itself on a terminal.
func Describe(src Source) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	add("%s", Printable(src.Path))
	add("Status: %s", src.Status.StatusText())
	if src.Error != "" {
		add("Problem: %s", Printable(src.Error))
	}
	for i, h := range src.Handlers {
		on := ""
		if h.Matcher != "" {
			on = " on " + Printable(h.Matcher)
		}
		add("")
		add("%d. %s%s", i+1, Printable(h.Event), on)
		if h.State != "" {
			add("   %s, does not run: %s", h.State, Printable(h.Problem))
		}
		if h.Command != "" {
			add("   runs: %s", Printable(h.Line()))
		}
		if h.If != "" {
			add("   only if: %s", Printable(h.If))
		}
		if h.TimeoutSec > 0 {
			add("   timeout: %gs", h.TimeoutSec)
		}
		if h.OnFailure != "" {
			add("   on failure: %s", Printable(h.OnFailure))
		}
	}
	if len(src.Files) > 0 {
		add("")
		add("Scripts this approval pins:")
		for _, f := range slices.Sorted(maps.Keys(src.Files)) {
			add("   %s  %s", Printable(f), src.Files[f])
		}
	}
	if len(src.Changes) > 0 {
		add("")
		add("Changed since the last decision:")
		for _, c := range src.Changes {
			add("   %s", Printable(c))
		}
	}
	if src.Scope == ScopePlugin && src.Status == StatusApproved {
		add("")
		add("Part of the plugin %s and approved with it; a change to any of its files", src.Plugin)
		add("stops them. Hooks run outside the sandbox with your rights.")
		add("Plugin hash: %s", src.Hash)
	}
	if src.ApprovalHash != "" {
		add("")
		for _, n := range src.Notes {
			add("Note: %s", Printable(n))
		}
		add("Hooks run outside the sandbox with your rights. Files these scripts load")
		add("in turn are not checked.")
		add("Hash: %s", src.ApprovalHash)
	}
	return out
}

// ApproveCommand is the command that opens the decision about src.
func ApproveCommand(src Source) string {
	if src.Scope == config.ScopeUser {
		return "onlybash hooks approve --user"
	}
	return "onlybash hooks approve --file " + src.File
}
