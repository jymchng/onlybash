package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/x/term"
)

// answers are what a person, or a script through a pipe, says to questions that
// are asked on a line.
type answers struct {
	*bufio.Reader
	tty term.File // nil without a terminal
}

func answersFrom(in io.Reader) *answers {
	a := &answers{Reader: bufio.NewReader(in)}
	if f, ok := in.(term.File); ok && term.IsTerminal(f.Fd()) {
		a.tty = f
	}
	return a
}

// ask shows a question and reads the line that answers it. At a terminal only
// what is typed after the question answers it.
func (a *answers) ask(w io.Writer, question string) (string, error) {
	a.dropEarly(w)
	fmt.Fprint(w, question)
	return a.ReadString('\n')
}

// dropEarly drops what was typed at the terminal so far and says so. A pipe
// keeps all of it: a script writes its answers in advance.
func (a *answers) dropEarly(w io.Writer) {
	if a.tty == nil {
		return
	}
	n := a.Buffered()
	_, _ = a.Discard(n)
	early := n > 0 || typedWaits(a.tty.Fd())
	dropTyped(a.tty.Fd())
	if early {
		fmt.Fprintln(w, "(What was typed before this question does not answer it.)")
	}
}

// yesOrNo asks until the answer is one. An empty line, or the end of the
// input, decides nothing.
func (a *answers) yesOrNo(w io.Writer, question string) folderAnswer {
	for {
		line, err := a.ask(w, question)
		line = strings.ToLower(strings.TrimSpace(line))
		switch line {
		case "y", "yes":
			return folderYes
		case "n", "no":
			return folderNo
		}
		if line == "" || err != nil || a.tty == nil {
			fmt.Fprintln(w)
			return folderLater
		}
		fmt.Fprintln(w, "Please answer y or n, or press Enter to decide later.")
	}
}
