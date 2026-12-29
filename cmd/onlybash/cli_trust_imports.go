package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/startedby"
	"github.com/jymchng/onlybash/internal/termtext"
)

// importsShown is how many files the question lists.
const importsShown = 20

// askAboutImports asks whether the project's instruction files may import
// files from outside dir, when they do and the person has not said yet;
// again is for a person who wants to decide anew after a no. It is false when
// the person left instead of answering.
func askAboutImports(dir string, again bool, in *person, w, stderr io.Writer) bool {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return true
	}
	loaded, err := runtime.ProjectInstructions(context.Background(), dir, nil, memory.Index{})
	if err != nil {
		return true // reported with the settings
	}
	if index, err := config.InstructionIndex(context.Background(), dir, memory.NewIndexer()); err == nil {
		loaded = append(loaded, runtime.RulesAbove(context.Background(), dir, index)...)
	}
	var outside []memory.Loaded
	for _, f := range loaded {
		if f.Why == memory.ImportOutside || again && f.Why == memory.ImportDeclined {
			outside = append(outside, f)
		}
	}
	if len(outside) == 0 {
		return true
	}
	answer, quiet := folderLater, false
	if in.dialog(w) {
		f, _ := termtext.File(w)
		answer, err = importsDialog(dir, outside, lipgloss.NewRenderer(f)).ask(in.tty, f)
		if err != nil {
			fmt.Fprintln(stderr, "onlybash:", err)
			return false
		}
		quiet = !again // the client's screen comes next
	} else {
		answer = askImportsOnLine(outside, in, w)
	}
	switch answer {
	case folderLeave:
		return false
	case folderLater:
		if !quiet {
			fmt.Fprintln(w, "Not decided. They are left out for now.")
		}
		return true
	}
	if startedby.Agent() {
		fmt.Fprintln(stderr, "onlybash:", startedby.Refusal())
		return true
	}
	if err := config.AnswerOutsideImports(dir, answer == folderYes); err != nil {
		fmt.Fprintln(stderr, "onlybash:", err)
		return true
	}
	switch {
	case quiet:
	case answer == folderYes:
		fmt.Fprintln(w, "They are loaded from the next task on.")
	default:
		fmt.Fprintln(w, "They are left out. To change that: onlybash trust")
	}
	return true
}

// importsMean says what a yes and a no do.
const importsMean = "Yes sends them to the model with every task here, with what they import and whatever such files the project names later. No leaves them out. You are asked once."

// importsFound says what the question is about.
func importsFound(outside []memory.Loaded) string {
	if slices.ContainsFunc(outside, func(f memory.Loaded) bool { return f.File.Above }) {
		return "Instructions from outside the folder, as imports of this project's files or as rules of a folder above it"
	}
	return "Instruction files of this project import files from outside the folder"
}

// importsDialog is the question as a dialog. The paths are the project's:
// they stand behind a bar.
func importsDialog(dir string, outside []memory.Loaded, r *lipgloss.Renderer) *trustDialog {
	d := (&trustDialog{
		title: "Load files from outside this folder?", about: dir,
		text: importsFound(outside) + ". " + importsMean,
		yes:  "Yes, load them", no: "No, leave them out", esc: "decide later",
	}).styled(r)
	d.details = func(width int) (out []string) {
		for _, f := range outside {
			from := "from @" + f.Named + " in " + f.From
			if f.File.Above {
				from = "a rule of " + f.From
			}
			for i, text := range []string{f.File.Path(), from} {
				for _, l := range hardLines(termtext.Printable(text), width-6-2*i) {
					out = append(out, "  "+d.dim.Render("│")+" "+strings.Repeat("  ", i)+l)
				}
			}
		}
		return out
	}
	return d
}

// askImportsOnLine is the question where no dialog can be shown.
func askImportsOnLine(outside []memory.Loaded, in *person, w io.Writer) folderAnswer {
	say(w, "\n%s:\n", importsFound(outside))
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
	say(w, "\n%s\nLoad files from outside this folder? [y/n] ", importsMean)
	line, _ := in.ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(line)) {
	case "y", "yes":
		return folderYes
	case "n", "no":
		return folderNo
	}
	fmt.Fprintln(w)
	return folderLater
}
