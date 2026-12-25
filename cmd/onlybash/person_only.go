package main

import (
	"io"
	"os"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/termtext"
)

// A permission mode ends with the session; an approval stays for every later
// one. So the commands that approve, trust or delete for good are the
// person's in every mode, and refuse in a command, hook or MCP server that
// OnlyBash runs.

func inAgentsCommand() bool { return os.Getenv(sandbox.InCommand) != "" }

// personsInput is in, where a person's answers come from; nil in a command of
// the agent, which can make itself a terminal.
func personsInput(in io.Reader) io.Reader {
	if inAgentsCommand() {
		return nil
	}
	return in
}

// notForAgent refuses `onlybash words…` in a command of the agent, and says
// what the person is to run and where.
func notForAgent(stderr io.Writer, words ...string) bool {
	if !inAgentsCommand() {
		return false
	}
	for i, w := range words {
		if strings.Trim(w, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:@") != "" || w == "" {
			words[i] = quoteArgs(words[i : i+1])
		}
	}
	wd, _ := os.Getwd()
	fail(stderr, errs.Errorf("nothing is changed: only you can do this, in any permission mode, and not a command that OnlyBash runs. Run it yourself, in a terminal of your own in %s:\n  onlybash %s",
		termtext.Printable(wd), termtext.Printable(strings.Join(words, " "))))
	return true
}

// withoutHash is args without --hash, which approves without a look.
func withoutHash(args []string) []string {
	var out []string
	for i := 0; i < len(args); i++ {
		name, _, given := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		if name == "hash" && args[i][0] == '-' {
			if !given {
				i++
			}
			continue
		}
		out = append(out, args[i])
	}
	return out
}
