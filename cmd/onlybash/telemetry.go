package main

import (
	"fmt"
	"io"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/daemon"
)

// printTelemetry is doctor's section on the export of usage, shown only when
// it is on here or in the daemon. Of an address it shows the host.
func printTelemetry(w io.Writer, l *daemon.Lock) (issues []string) {
	here := config.Telemetry()
	running := ""
	if l != nil {
		running = l.Telemetry
	}
	if !here.On() && running == "" {
		return here.Problems
	}
	fmt.Fprintln(w, "\nOpenTelemetry export")
	if running != "" {
		fmt.Fprintf(w, "- the running daemon sends %s\n", running)
	}
	if l != nil && running != here.Summary() {
		if here.On() {
			fmt.Fprintf(w, "- this terminal asks for %s\n", here.Summary())
		} else {
			fmt.Fprintln(w, "- this terminal does not ask for it")
		}
		issues = append(issues, "the daemon read the OpenTelemetry variables when it started, and they are others here: `onlybash restart` gives it these")
	} else if l == nil {
		fmt.Fprintf(w, "- the next daemon sends %s\n", here.Summary())
	}
	return append(issues, here.Problems...)
}
