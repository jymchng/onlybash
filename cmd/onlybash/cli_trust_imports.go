package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/termtext"
)

// importsShown is how many files the question lists.
const importsShown = 20

// askAboutImports asks whether the project's instruction files may import
// files from outside dir, when they do and the person has not said yet;
// again is for a person who wants to decide anew after a no.
func askAboutImports(dir string, again bool, in *bufio.Reader, w, stderr io.Writer) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return
	}
	loaded, err := runtime.ProjectInstructions(context.Background(), dir, nil, memory.Index{})
	if err != nil {
		return // reported with the settings
	}
	var outside []memory.Loaded
	for _, f := range loaded {
		if f.Why == memory.ImportOutside || again && f.Why == memory.ImportDeclined {
			outside = append(outside, f)
		}
	}
	if len(outside) == 0 {
		return
	}
	if slices.ContainsFunc(outside, func(f memory.Loaded) bool { return f.File.Above }) {
		say(w, "\nInstructions from outside the folder, as imports of this project's files or as rules of a folder above it:\n")
	} else {
		say(w, "\nInstruction files of this project import files from outside the folder:\n")
	}
	for _, f := range outside[:min(len(outside), importsShown)] {
		fmt.Fprintf(w, "  %s\n", termtext.Printable(f.File.Path()))
		if f.File.Above {
			fmt.Fprintf(w, "    a rule of %s\n", termtext.Printable(f.From))
			continue
		}
		from, in := "    from @"+termtext.Printable(f.Named)+" in", termtext.Printable(f.From)
		if wide := termtext.Width(w); wide > 0 && ansi.StringWidth(from+" "+in) > wide {
			in = "\n      " + in // whole, on a row of its own
		} else {
			in = " " + in
		}
		fmt.Fprintln(w, from+in)
	}
	if n := len(outside) - importsShown; n > 0 {
		fmt.Fprintf(w, "  and %d more\n", n)
	}
	say(w, "\nYes sends them to the model with every task here, with what they import and whatever such files the project names later. No leaves them out. You are asked once.\nLoad files from outside this folder? [y/n] ")
	line, _ := in.ReadString('\n')
	yes := false
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		yes = true
	case "n", "no":
	default:
		fmt.Fprintln(w, "\nNot decided. They are left out for now.")
		return
	}
	if err := config.AnswerOutsideImports(dir, yes); err != nil {
		fmt.Fprintln(stderr, "onlybash:", err)
		return
	}
	if yes {
		fmt.Fprintln(w, "They are loaded from the next task on.")
	} else {
		fmt.Fprintln(w, "They are left out. To change that: onlybash trust")
	}
}
