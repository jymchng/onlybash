package main

import (
	"errors"
	"flag"
	"strings"
)

// sharedHelp is the help of a command whose subcommands have one text, when
// --help stands where the subcommand's first argument would. Further on it
// may be part of a value, or of a server's command line. "" is: no such case.
func sharedHelp(cmd string, rest []string) string {
	at := 1
	if cmd == "version" || cmd == "completion" && len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		at = 0
	}
	if len(rest) <= at || rest[at] != "-h" && rest[at] != "-help" && rest[at] != "--help" {
		return ""
	}
	switch cmd {
	case "config":
		return configUsage
	case "mcp":
		return mcpUsage
	case "auth":
		return authUsage
	case "skills":
		return skillsUsage
	case "completion":
		return "usage: onlybash completion bash|zsh|fish|powershell\n\nPrint a script that completes commands, flags and session names in that shell."
	case "web":
		return "usage: " + webUsage
	case "version":
		return "usage: onlybash version [--json]\n\nPrint build information."
	}
	return ""
}

// flagExit is the exit code after a flag set has said what is wrong, or its
// help.
func flagExit(err error) int {
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	return exitUsage
}
