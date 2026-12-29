package hooks

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/termtext"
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
		return "off: disableAllHooks, allowManagedHooksOnly or strictPluginOnlyCustomization"
	case StatusUntrusted:
		return "approved; waits for `onlybash trust`, as the file is a project's"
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
	return DescribeIn(src, func(text string) string { return text })
}

// DescribeIn is Describe in another language: say translates each sentence
// that is the program's, with its places for what is from the file. It also
// gets the reasons written elsewhere, whole, and may not know them.
func DescribeIn(src Source, say func(string) string) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(say(format), args...)) }
	raw := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	raw("%s", termtext.Printable(src.Path))
	switch src.Kind {
	case KindSkill:
		add("In the skill %s: from its first use to the end of the conversation", termtext.Printable(src.Name))
	case KindAgent:
		add("In the agent %s: while it runs", termtext.Printable(src.Name))
	}
	add("Status: %s", say(src.Status.StatusText()))
	if src.Error != "" {
		add("Problem: %s", termtext.Printable(say(src.Error)))
	}
	for i, h := range src.Handlers {
		raw("")
		if h.Matcher != "" {
			add("%d. %s on %s", i+1, termtext.Printable(h.Event), termtext.Printable(h.Matcher))
		} else {
			raw("%d. %s", i+1, termtext.Printable(h.Event))
		}
		if h.State != "" {
			add("   %s, does not run: %s", say(h.State), termtext.Printable(say(h.Problem)))
		}
		switch {
		case h.URL != "":
			add("   sends its input to: %s", termtext.Printable(h.URL))
			if len(h.HeaderNames) > 0 {
				add("   with the headers: %s", termtext.Printable(strings.Join(h.HeaderNames, ", ")))
			}
			if len(h.EnvVars) > 0 {
				add("   which may hold: $%s", termtext.Printable(strings.Join(h.EnvVars, ", $")))
			}
		case h.Type == typeMCP:
			add("   calls the MCP tool: %s of the server %s, without asking", termtext.Printable(h.Tool), termtext.Printable(h.Server))
			if h.Input != nil {
				add("   with: %s", termtext.Printable(string(h.Input)))
			}
		case h.Type == typePrompt:
			with := say("the conversation's model")
			if h.Model != "" {
				with = termtext.Printable(h.Model)
			}
			add("   asks %s, at your cost, with the event's data: %s", with, termtext.Printable(h.Prompt))
			if h.ContinueOnBlock {
				add("   after a no the agent goes on, with the reason")
			}
		case h.Type == typeAgent:
			with := say("the conversation's model")
			if h.Model != "" {
				with = termtext.Printable(h.Model)
			}
			add("   starts a subagent on %s, at your cost, with the event's data: %s", with, termtext.Printable(h.Prompt))
			add("   it may read, and use without asking what your allow rules allow")
		case h.Command != "":
			add("   runs: %s", termtext.Printable(h.Line()))
		}
		if h.AsyncRewake {
			add("   in the background; with exit code 2 the agent is told what it printed")
		} else if h.Async {
			add("   in the background; the agent reads what its JSON says with the next request")
		}
		if h.Once && src.Kind == KindSkill {
			add("   once: not again after it succeeded")
		}
		if h.Shell != "" {
			add("   in PowerShell")
		}
		if h.If != "" {
			add("   only if: %s", termtext.Printable(h.If))
		}
		if h.TimeoutSec > 0 {
			add("   timeout: %gs", h.TimeoutSec)
		}
		if h.OnFailure != "" {
			add("   on failure: %s", termtext.Printable(h.OnFailure))
		}
	}
	if len(src.Files) > 0 {
		raw("")
		add("Scripts this approval pins:")
		for _, f := range slices.Sorted(maps.Keys(src.Files)) {
			raw("   %s  %s", termtext.Printable(f), src.Files[f])
		}
	}
	if len(src.Changes) > 0 {
		raw("")
		add("Changed since the last decision:")
		for _, c := range src.Changes {
			raw("   %s", termtext.Printable(say(c)))
		}
	}
	if src.Scope == ScopePlugin && src.Status == StatusApproved {
		raw("")
		add("Part of the plugin %s and approved with it; a change to any of its files", src.Plugin)
		add("stops them. Hooks run outside the sandbox with your rights.")
		add("Plugin hash: %s", src.Hash)
	}
	if src.ApprovalHash != "" {
		raw("")
		for _, n := range src.Notes {
			add("Note: %s", termtext.Printable(say(n)))
		}
		add("Hooks run outside the sandbox with your rights. Files these scripts load")
		add("in turn are not checked.")
		add("Hash: %s", src.ApprovalHash)
	}
	return out
}

// ApproveCommand is the command that opens the decision about src.
func ApproveCommand(src Source) string {
	if src.Kind != "" {
		file := src.File
		if strings.HasPrefix(file, "~/") {
			file = src.Path
		}
		return "onlybash hooks approve --file " + shellQuote(file)
	}
	if src.Scope == config.ScopeUser {
		return "onlybash hooks approve --user"
	}
	return "onlybash hooks approve --file " + src.File
}
