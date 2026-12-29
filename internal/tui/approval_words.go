package tui

// The two pages that ask for an approval in full: a file with hooks, and a
// plugin. The packages that run them write the text and pass each sentence of
// the program through a function; here that function translates. As with a
// permission question it is all or nothing: one sentence that is not known,
// such as the reason why a hook cannot run, and the page is in English as a
// whole, its choices and keys included.

import (
	"strings"

	"github.com/jymchng/onlybash/internal/i18n"
)

// hookReasons are what the daemon says of a file or a hook, whole. A name
// with a space could be the rest of a sentence that is not known.
var hookReasons = func() []phrase {
	ps := phrases(
		i18n.Mark("%s changed"),
		i18n.Mark("%s is new"),
		i18n.Mark("%s is gone"),
		i18n.Mark("%s is taken from whatever project is open, so it cannot be pinned"),
		i18n.Mark("this file was approved before OnlyBash ran %s hooks; approve it again"),
	)
	for i := range ps {
		ps[i].args = func(args []string) bool { return !strings.Contains(args[0], " ") }
	}
	return ps
}()

// inFull writes a page with the interface's language, or in English.
func inFull(around []string, write func(say func(string) string) []string) ([]string, tongue) {
	asIs := func(text string) string { return text }
	if i18n.Current() == "en" {
		return write(asIs), false
	}
	known := true
	say := func(text string) string {
		if text == "" || i18n.Has(text) {
			return i18n.Look(text)
		}
		out, ok := sayAs(text, hookReasons)
		known = known && ok
		return out
	}
	for _, text := range around {
		say(text)
	}
	if lines := write(say); known {
		return lines, true
	}
	return write(asIs), false
}

// hookPageChrome is what the page of a file with hooks says around it.
var hookPageChrome = []string{
	i18n.Mark("Hooks in %s"),
	i18n.Mark("lines %d-%d of %d · pgup/pgdn"),
	i18n.Mark("This is another machine's file: decide there, with onlybash hooks approve."),
	i18n.Mark("Read to the end first (pgdn), then approve."),
	i18n.Mark("Approve"),
	i18n.Mark("Deny"),
	i18n.Mark("Back"),
	i18n.Mark("↑/↓ to navigate · enter to select · esc to go back"),
}

// hookPageTexts are the sentences of hooks.DescribeIn.
var hookPageTexts = []string{
	i18n.Mark("In the skill %s: from its first use to the end of the conversation"),
	i18n.Mark("In the agent %s: while it runs"),
	i18n.Mark("Status: %s"),
	i18n.Mark("Problem: %s"),
	i18n.Mark("%d. %s on %s"),
	i18n.Mark("   %s, does not run: %s"),
	i18n.Mark("   sends its input to: %s"),
	i18n.Mark("   with the headers: %s"),
	i18n.Mark("   which may hold: $%s"),
	i18n.Mark("   calls the MCP tool: %s of the server %s, without asking"),
	i18n.Mark("   with: %s"),
	i18n.Mark("the conversation's model"),
	i18n.Mark("   asks %s, at your cost, with the event's data: %s"),
	i18n.Mark("   after a no the agent goes on, with the reason"),
	i18n.Mark("   starts a subagent on %s, at your cost, with the event's data: %s"),
	i18n.Mark("   it may read, and use without asking what your allow rules allow"),
	i18n.Mark("   runs: %s"),
	i18n.Mark("   in the background; with exit code 2 the agent is told what it printed"),
	i18n.Mark("   in the background; the agent reads what its JSON says with the next request"),
	i18n.Mark("   once: not again after it succeeded"),
	i18n.Mark("   in PowerShell"),
	i18n.Mark("   only if: %s"),
	i18n.Mark("   timeout: %gs"),
	i18n.Mark("   on failure: %s"),
	i18n.Mark("Scripts this approval pins:"),
	i18n.Mark("Changed since the last decision:"),
	i18n.Mark("Part of the plugin %s and approved with it; a change to any of its files"),
	i18n.Mark("stops them. Hooks run outside the sandbox with your rights."),
	i18n.Mark("Plugin hash: %s"),
	i18n.Mark("Note: %s"),
	i18n.Mark("Hooks run outside the sandbox with your rights. Files these scripts load"),
	i18n.Mark("in turn are not checked."),
	i18n.Mark("Hash: %s"),
	i18n.Mark("invalid"),
	i18n.Mark("unsupported"),
	i18n.Mark("not approved"),
	i18n.Mark("the hook definitions changed"),
}

// pluginPageChrome is what the review of a plugin says around it.
var pluginPageChrome = []string{
	i18n.Mark("Install this plugin?"),
	i18n.Mark("Update this plugin?"),
	i18n.Mark("↓ or space for %d more lines, then you can approve · esc to go back"),
	i18n.Mark("⚠ Make sure you trust a plugin before you install it: it runs with your rights."),
	i18n.Mark("Install for you (user scope)"),
	i18n.Mark("Install for all collaborators on this repository (project scope)"),
	i18n.Mark("Install for you, in this repo only (local scope)"),
	i18n.Mark("Update now"),
	i18n.Mark("Back to plugin list"),
	i18n.Mark("↑/↓ to navigate · enter to select · esc to go back"),
}

// pluginPageTexts are the sentences of plugins.Bundle.TextIn.
var pluginPageTexts = []string{
	i18n.Mark("Problem: %s"),
	i18n.Mark("MCP server %s: %s"),
	i18n.Mark("from the bundle %s"),
	i18n.Mark("; the secret %s stands in its command line, where other programs on this computer can read it"),
	i18n.Mark("runs %s"),
	i18n.Mark("connects to %s"),
	i18n.Mark(" in %s"),
	i18n.Mark("; runs for its headers: %s"),
	i18n.Mark("hooks (unreadable): %s"),
	i18n.Mark("hook on %s (unreadable): %s"),
	i18n.Mark("hook on %s: %s"),
	i18n.Mark(" and %d more"),
	i18n.Mark("It would run or connect to, with your rights:"),
	i18n.Mark("It starts nothing by itself: no MCP servers, hooks or monitors."),
	i18n.Mark("  (hooks run by themselves at these points, outside any sandbox; approving the plugin approves them)"),
	i18n.Mark("  (monitors run by themselves until the conversation ends, outside any sandbox; the agent is told what they print)"),
	i18n.Mark(" (kept secret)"),
	i18n.Mark("%d files, %d KiB"),
	i18n.Mark("What it runs or connects to changed:"),
	i18n.Mark("The commands it runs are the same."),
	i18n.Mark("  … %d more"),
	i18n.Mark("Skills"),
	i18n.Mark("Commands"),
	i18n.Mark("Agents"),
	i18n.Mark("Output styles"),
	i18n.Mark("Themes"),
	i18n.Mark("Workflows, which start agents"),
	i18n.Mark("Asks you for"),
	i18n.Mark("Needs the plugins"),
	i18n.Mark("Programs in the package"),
	i18n.Mark("Not supported by OnlyBash"),
	i18n.Mark("Left out"),
	i18n.Mark("Programs and configuration changed:"),
	i18n.Mark("Instructions and other files changed:"),
	i18n.Mark("monitor %s, from the first use of /%s: runs %s"),
	i18n.Mark("monitor %s, from the start of a conversation: runs %s"),
	i18n.Mark("program for the agent's commands: %s"),
	i18n.Mark("From %s"),
	i18n.Mark("Commit %s"),
	i18n.Mark("Content %s"),
	i18n.Mark("The new version:"),
	i18n.Mark("The installed copy was changed or damaged, so there is nothing to compare with. Read all of it:"),
	i18n.Mark("The plugin is the same, but OnlyBash runs more kinds of hooks than when you approved it. Read all of it:"),
	i18n.Mark("The plugin is the same, but OnlyBash now uses its monitors and the programs in its bin/. Read all of it:"),
	i18n.Mark("%d plugins, because the first one needs the others: %s"),
	i18n.Mark("It needs these, which are installed and get switched on: %s"),
	i18n.Mark("Not installed with it: %s"),
}
