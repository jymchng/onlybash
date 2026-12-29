package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/tui"
)

// notRepeated are the flags that say how the conversation began, or that it
// keeps itself; a token is a secret.
var notRepeated = strings.Fields("c continue r resume from-pr fork-session session-id n name w worktree workspace token model provider agent permission-mode init maintenance")

// sayHowToResume prints what still runs and the command that opens the
// conversation again, with the flags it was started with. dir is where it went
// with /cd, "" when it is in the shell's folder.
func sayHowToResume(w io.Writer, fs *flag.FlagSet, args []string, dir string, end tui.Quit) {
	if end.SessionID == "" || !end.Turned {
		return
	}
	if end.GoesOn != "" {
		fmt.Fprintln(w, "Goes on in the background: "+end.GoesOn)
	}
	words := []string{"onlybash"}
	if n := envvar.Get(envvar.ResumeHintCommand); n != "" && n[0] != '-' && strings.IndexFunc(n, notInName) < 0 {
		words[0] = n
	}
	goal := flag.NewFlagSet("", flag.ContinueOnError)
	(&goalFlowFlags{}).register(goal)
	for i := 0; i < len(args); i++ {
		name, value, inline := strings.Cut(strings.TrimLeft(args[i], "-"), "=")
		f, word := fs.Lookup(name), args[i:i+1]
		if f == nil {
			continue
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); !inline && (!ok || !b.IsBoolFlag()) && i+1 < len(args) {
			word = args[i : i+2]
			i++
		}
		if name == "plugin-url" && strings.Contains(word[len(word)-1], "?") {
			continue // what follows the "?" can be a key
		}
		if !slices.Contains(notRepeated, name) && goal.Lookup(name) == nil && (name != "server" || !inline || value != "") {
			words = append(words, word...)
		}
	}
	for i, word := range words {
		words[i] = shellWord(word)
	}
	if dir != "" {
		words = append([]string{"cd", shellWord(dir), "&&"}, words...)
	}
	fmt.Fprintln(w, "Resume this session with: "+termtext.Printable(strings.Join(append(words, "--resume", end.SessionID), " ")))
}

func notInName(r rune) bool {
	return r != '-' && r != '_' && (r > unicode.MaxASCII || !unicode.IsLetter(r) && !unicode.IsDigit(r))
}

// shellWord quotes a word when a shell would not take it as it is.
func shellWord(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool { return notInName(r) && !strings.ContainsRune("=/.,:@%+", r) }) < 0 {
		return s
	}
	return quoteArgs([]string{s})
}
