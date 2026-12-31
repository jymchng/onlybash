package main

import (
	"bufio"
	"cmp"
	"fmt"
	"io"

	"github.com/charmbracelet/x/term"
)

// answers are what a person, or a script through a pipe, says to questions that
// are asked on a line.
type answers struct {
	*bufio.Reader
	tty   term.File // nil without a terminal
	early string    // typedEarly in the question's language, "" for English
}

// typedEarly says what became of text that was typed too early.
const typedEarly = "(What was typed before this question does not answer it.)"

func answersFrom(in io.Reader) *answers {
	a := &answers{Reader: bufio.NewReader(in)}
	if f, ok := in.(term.File); ok && term.IsTerminal(f.Fd()) {
		a.tty = f
	}
	return a
}

// ask shows a question and reads the line that answers it. At a terminal only
// what is typed after the question answers it, and only with Enter: a line that
// the end of the input cuts off is empty.
func (a *answers) ask(w io.Writer, question string) (string, error) {
	a.dropEarly(w)
	fmt.Fprint(w, question)
	line, err := a.ReadString('\n')
	if err != nil && a.tty != nil {
		line = ""
	}
	return line, err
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
		fmt.Fprintln(w, cmp.Or(a.early, typedEarly))
	}
}
