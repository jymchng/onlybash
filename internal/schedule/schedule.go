// Package schedule is what the CLI and the TUI share about scheduled prompts
// (PRD-063): the arguments of "schedule add" and how a schedule is shown.
package schedule

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

const timeLayout = "Mon 2006-01-02 15:04"

// AddUsage is the usage line of add.
const AddUsage = `schedule add (--at T | --every 2h | --daily 09:00 | --weekly "mon,wed 09:00")
    [--dir D | --session ID] [--name N] [--model M] [--effort E] [--permission-mode P]
    [--isolation worktree] [--max-turns N] [--max-runtime SECONDS] [--max-budget USD]
    [--expires DATE|never] PROMPT`

// ParseAdd reads the arguments of add. dir is the folder a relative --dir is
// under, and the default without --dir and --session.
func ParseAdd(args []string, dir string) (core.ScheduleRequest, error) {
	var in core.ScheduleRequest
	fs := flag.NewFlagSet("schedule add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var every time.Duration
	fs.StringVar(&in.At, "at", "", "")
	fs.DurationVar(&every, "every", 0, "")
	fs.StringVar(&in.Daily, "daily", "", "")
	fs.StringVar(&in.Weekly, "weekly", "", "")
	fs.StringVar(&in.ProjectDir, "dir", "", "")
	fs.StringVar(&in.SessionID, "session", "", "")
	fs.StringVar(&in.Name, "name", "", "")
	fs.StringVar(&in.Model, "model", "", "")
	fs.StringVar(&in.Effort, "effort", "", "")
	fs.StringVar(&in.PermissionMode, "permission-mode", "", "")
	fs.StringVar(&in.Isolation, "isolation", "", "")
	fs.IntVar(&in.MaxTurns, "max-turns", 0, "")
	fs.IntVar(&in.MaxRuntime, "max-runtime", 0, "")
	fs.Float64Var(&in.MaxBudget, "max-budget", 0, "")
	fs.StringVar(&in.Expires, "expires", "", "")
	// Flags may follow the prompt.
	var words []string
	for rest := args; ; {
		if err := fs.Parse(rest); err != nil {
			return in, err
		}
		if rest = fs.Args(); len(rest) == 0 {
			break
		}
		words, rest = append(words, rest[0]), rest[1:]
	}
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == "every" })
	if in.EverySeconds = int64(every / time.Second); set && in.EverySeconds == 0 {
		return in, errs.Errorf("--every %s: at least 60s", every)
	}
	in.Prompt = strings.Join(words, " ")
	if in.SessionID == "" {
		if in.ProjectDir == "" {
			in.ProjectDir = dir
		} else if !filepath.IsAbs(in.ProjectDir) {
			in.ProjectDir = filepath.Join(dir, in.ProjectDir)
		}
	}
	return in, nil
}

// Split cuts a command line into words; quotes and backslashes work as in a
// shell.
func Split(line string) ([]string, error) {
	var out []string
	var b calls.Builder
	var quote rune
	open, escaped := false, false
	for _, r := range line {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped, open = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, open = r, true
		case r == ' ' || r == '\t' || r == '\n':
			if open {
				out = append(out, b.String())
				b.Reset()
				open = false
			}
		default:
			b.WriteRune(r)
			open = true
		}
	}
	if quote != 0 || escaped {
		return nil, errs.Errorf("unfinished quote")
	}
	if open {
		out = append(out, b.String())
	}
	return out, nil
}

// Card describes a schedule in full: before it is saved, and for show.
func Card(v *core.ScheduleView) string {
	var b calls.Builder
	row := func(k, val string) {
		if val != "" {
			fmt.Fprintf(&b, "%-9s %s\n", k+":", val)
		}
	}
	row("name", v.Name)
	row("when", v.When())
	if v.SessionID != "" {
		row("session", v.SessionID+" (keeps its own model and mode)")
	} else {
		row("folder", v.ProjectDir+" (a new session each run)")
		mode := string(v.PermissionMode)
		if mode == "" {
			mode = "your settings' default"
		}
		if v.PermissionMode == core.PermBypass {
			mode += "; every command runs without asking"
		} else {
			mode += "; what needs your approval is refused"
		}
		row("mode", mode)
		row("model", v.Model)
		row("effort", v.Effort)
		row("isolation", v.Isolation)
	}
	var limits []string
	if v.MaxTurns > 0 {
		limits = append(limits, fmt.Sprintf("%d turns", v.MaxTurns))
	}
	if v.MaxRuntime > 0 {
		limits = append(limits, fmt.Sprintf("%d s", v.MaxRuntime))
	}
	if v.MaxBudget > 0 {
		limits = append(limits, fmt.Sprintf("$%.2f", v.MaxBudget))
	}
	if len(limits) == 0 {
		limits = []string{"none"}
	}
	row("limits", strings.Join(limits, ", ")+" per run")
	if v.Repeats() || v.ExpiresAt != nil {
		exp := "never"
		if v.ExpiresAt != nil {
			exp = v.ExpiresAt.Local().Format(timeLayout)
		}
		row("expires", exp)
	}
	next := make([]string, 0, len(v.NextTimes))
	for _, t := range v.NextTimes {
		next = append(next, t.Local().Format(timeLayout))
	}
	row("next", strings.Join(next, ", "))
	row("prompt", Clean(v.Prompt))
	return b.String()
}

// Reboot is what every creation says.
const Reboot = "It runs while OnlyBash's daemon runs. After a reboot or `onlybash stop`, nothing runs until OnlyBash is next used."

// Status is the state column: "active", or "paused: why".
//
//go:noinline
func Status(s *core.Schedule) string {
	if s.StatusReason == "" {
		return string(s.Status)
	}
	return string(s.Status) + ": " + Clean(s.StatusReason)
}

// Next is the next slot, "-" for none.
func Next(s *core.Schedule) string {
	if s.NextAt == nil {
		return "-"
	}
	return s.NextAt.Local().Format(timeLayout)
}

// RunLine describes one run.
func RunLine(r core.ScheduleRun) string {
	line := r.Slot.Local().Format(timeLayout) + "  " + r.Outcome
	if r.Manual {
		line += " (run by hand)"
	}
	if r.Missed > 0 {
		line += fmt.Sprintf(" (missed: %d)", r.Missed)
	}
	line += "  " + r.SessionID
	if r.Reason != "" {
		line += "  " + Clean(r.Reason)
	}
	if len(r.Shells) > 0 {
		line += "  still running: " + Clean(strings.Join(r.Shells, ", "))
	}
	return line
}

// Clean makes text safe for one terminal line.
func Clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || (r >= 0x7f && r < 0xa0) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
