package shell

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// longLine is the most that one argument holds: Linux takes 128 KiB, and
// says "argument list too long" to more.
const longLine = 120_000

// Args are the arguments that have the shell at path run line. A long one, a
// file written with a heredoc, goes in parts that the shell puts together. That does
// not help on Windows, where the whole command line has 32,767 characters.
func Args(path, line string) []string {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
	if len(line) <= longLine || !slices.Contains([]string{"sh", "bash", "dash", "zsh", "ksh"}, base) {
		return []string{"-c", line}
	}
	// The parts are its $1, $2, … until "set --" runs, so the line sees none.
	var parts []string
	names := "set --\n"
	for i := 1; line != ""; i++ {
		n := min(len(line), longLine)
		for n < len(line) && !utf8.RuneStart(line[n]) && n > longLine-utf8.UTFMax {
			n-- // the sandbox's helper takes whole characters
		}
		parts, line = append(parts, line[:n]), line[n:]
		names += "${" + strconv.Itoa(i) + "}"
	}
	return append([]string{"-c", `eval "` + names + `"`, path}, parts...)
}
