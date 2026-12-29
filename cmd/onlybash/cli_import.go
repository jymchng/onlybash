package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/importing"
)

func init() {
	subcommands["import"] = runImport
	simpleHelp["import"] = importing.Usage + `

Bring over what you set up for Claude Code, Codex, Gemini CLI or Cursor:
settings, instructions, MCP servers, commands, agents and skills, yours and
those of this folder. It
lists what it found and asks.

  --dry-run  only list
  --yes, -y  import without asking, except what would replace something

No key is copied: you are told which variables to set. An imported server
stays off until you turn it on.`
}

func runImport(args []string, stdout, stderr io.Writer) int {
	return runImportFrom(args, os.Stdin, stdout, stderr)
}

func runImportFrom(args []string, in io.Reader, stdout, stderr io.Writer) int {
	sources, dry, yes, err := importing.Words(args)
	if err != nil {
		return usageError(stderr, err.Error())
	}
	if !dry && notForAgent(stderr, append([]string{"import"}, args...)...) {
		return exitError
	}
	wd, err := os.Getwd()
	if err != nil {
		return fail(stderr, err)
	}
	f := importing.Scan(importing.Here(wd), sources...)
	fmt.Fprintln(stdout, f.Text)
	if dry {
		fmt.Fprintln(stdout, "\nDry run: nothing was imported.")
	}
	if dry || len(f.Items) == 0 {
		return exitOK
	}
	on := importing.New
	if !yes {
		if !purgeTerminal() {
			say(stderr, "\nonlybash: nothing was imported: nobody can answer here. In a script add --yes.\n")
			return exitError
		}
		var numbers []string
		for i := range f.Items {
			numbers = append(numbers, strconv.Itoa(i))
		}
		answers := bufio.NewReader(in)
		ask := func(question string) string {
			fmt.Fprint(stdout, question)
			line, _ := answers.ReadString('\n')
			return strings.ToLower(strings.TrimSpace(line))
		}
		answer := ask("\nWhich ones? [all, none, or numbers such as 1,3] ")
		chosen, err := chosenNames(numbers, answer)
		if err != nil {
			return fail(stderr, err)
		}
		if len(chosen) == 0 {
			fmt.Fprintln(stdout, "\nNothing was imported.")
			return exitOK
		}
		picked := map[*importing.Item]bool{}
		for i, it := range f.Items {
			if picked[it] = slices.Contains(chosen, numbers[i]) && (answer[0] != 'a' || !it.Unsure); picked[it] && it.Replaces {
				picked[it] = answer[0] != 'a' && strings.HasPrefix(ask("Replace "+it.Title+"? [y/N] "), "y")
			}
		}
		on = func(it *importing.Item) bool { return picked[it] }
	}
	text, ok := f.Import(on)
	fmt.Fprintln(stdout, "\n"+text)
	if !ok {
		return exitError
	}
	return exitOK
}
