// Package crash writes what is known about a failure of OnlyBash itself to a
// log file a person can read and pass on: the time, the version, the kind of
// failure and the stack. A panic's own text can hold anything (a prompt, a
// key), so only the texts of Go's runtime are kept.
package crash

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Keep is how many crash logs stay in the folder.
const Keep = 20

// Log is the folder of crash logs. A nil Log writes nothing.
type Log struct {
	Dir     string
	Version string
}

// Panic records a recovered panic: where is what was running ("a turn"),
// value what recover returned, stack debug.Stack(). It returns the log's
// path, "" when it could not be written.
func (l *Log) Panic(where string, value any, stack []byte) string {
	return l.Write(where, Reason(value), string(stack))
}

// Write records a failure. reason and stack must hold nothing private: see
// Reason and Clean.
func (l *Log) Write(where, reason, stack string) string {
	if l == nil || l.Dir == "" {
		return ""
	}
	if err := os.MkdirAll(l.Dir, 0o700); err != nil {
		return ""
	}
	now := time.Now().UTC()
	f, err := os.CreateTemp(l.Dir, "crash-"+now.Format("20060102T150405")+"-*.log")
	if err != nil {
		return ""
	}
	_, werr := fmt.Fprintf(f, "OnlyBash %s, %s/%s\nTime: %s\nIn: %s\nReason: %s\n\n%s\n",
		l.Version, runtime.GOOS, runtime.GOARCH, now.Format(time.RFC3339), where, reason, strings.TrimSpace(stack))
	if cerr := f.Close(); werr != nil || cerr != nil {
		_ = os.Remove(f.Name())
		return ""
	}
	l.prune()
	return f.Name()
}

func (l *Log) prune() {
	// Glob sorts, and the names begin with the time.
	old, _ := filepath.Glob(filepath.Join(l.Dir, "crash-*.log"))
	for len(old) > Keep {
		_ = os.Remove(old[0])
		old = old[1:]
	}
}

// Sentence tells the person that a recovered panic ended what; path is its
// log, "" without one.
func Sentence(what, path string) string {
	s := "OnlyBash made a mistake of its own and stopped " + what + "."
	if path != "" {
		s += " Log: " + path
	}
	return s
}

// Reason describes a panic's value without text that a program, a person or
// a model wrote.
func Reason(value any) string {
	if e, ok := value.(runtime.Error); ok {
		return e.Error() // "index out of range [3] with length 3"
	}
	return fmt.Sprintf("panic with a %T (its text is left out: it could be private)", value)
}

var (
	stackStart = lazyregexp.New(`^goroutine \d+ `)
	stackLine  = lazyregexp.New(`^(goroutine \d+ .*|created by .*|\S+\(.*\)|\t\S.*\.(go|s):\d+.*|\.\.\..*|)$`)
)

// Clean reads what the Go runtime printed as the process died, and returns
// the reason and the stack without the panic's own text. ok is false when it
// holds no crash.
func Clean(raw string) (reason, stack string, ok bool) {
	var kept []string
	private := false
	for _, line := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		switch {
		case len(kept) > 0:
			if stackLine.MatchString(line) {
				kept = append(kept, line)
			}
		case stackStart.MatchString(line):
			kept = append(kept, line)
		case strings.HasPrefix(line, "fatal error: "), strings.HasPrefix(line, "runtime: out of memory"):
			reason = line
		case strings.HasPrefix(line, "panic: runtime error: "):
			reason = strings.TrimPrefix(line, "panic: ")
		case strings.HasPrefix(line, "panic: "):
			private = true
		}
	}
	if reason == "" && private {
		reason = "panic (its text is left out: it could be private)"
	}
	return reason, strings.Join(kept, "\n"), reason != ""
}
