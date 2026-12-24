package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"
)

// PrintShell is a background shell a print-mode run left running (PRD-062).
type PrintShell struct {
	ID      string `json:"id"`
	Command string `json:"command"`
}

// RunningShells lists the session's running background shells. It returns
// nil when they cannot be listed, and with --no-session-persistence, where
// the daemon stops them as it deletes the session.
func RunningShells(ctx context.Context, opts *Options, sessionID string) []PrintShell {
	if opts.Client == nil || sessionID == "" || opts.NoPersistence {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	shells, err := opts.Client.ListShells(ctx, sessionID)
	if err != nil {
		return nil // the run's own output matters more than this note
	}
	var out []PrintShell
	for _, sh := range shells {
		if sh.Background && sh.State == "running" {
			out = append(out, PrintShell{ID: sh.ID, Command: sh.Command})
		}
	}
	return out
}

// ReportShells writes one line to stderr about shells still running.
func ReportShells(ctx context.Context, opts *Options, sessionID string) {
	shells := RunningShells(ctx, opts, sessionID)
	if len(shells) == 0 {
		return
	}
	w := opts.Err
	if w == nil {
		w = os.Stderr
	}
	names := make([]string, len(shells))
	for i, sh := range shells {
		// The model wrote the command: keep it from driving the terminal.
		cmd := oneLine(strings.Map(func(r rune) rune {
			if !unicode.IsSpace(r) && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
				return -1
			}
			return r
		}, sh.Command))
		if r := []rune(cmd); len(r) > 80 {
			cmd = string(r[:79]) + "…"
		}
		names[i] = sh.ID + " (" + cmd + ")"
	}
	fmt.Fprintf(w, "%d background %s still running: %s\n", len(shells), plural1(len(shells), "shell", "shells"), strings.Join(names, ", "))
}
