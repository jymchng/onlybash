package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/web"
)

// printWeb says whether the browser UI runs, from where it can be reached and
// how many browsers can come in. Silent while it is not in use.
func printWeb(ctx context.Context, w io.Writer) (issues []string) {
	devices := web.OpenDevices(config.Home())
	running, err := devices.Running(ctx)
	list, lerr := devices.List()
	if err == nil {
		err = lerr
	}
	if errors.Is(err, fs.ErrPermission) {
		return nil // in a sandboxed command, which cannot see the list
	}
	if err != nil {
		return []string{"the browser UI: " + err.Error()}
	}
	if len(running)+len(list) == 0 {
		return nil
	}
	fmt.Fprintln(w, "\nBrowser UI")
	for _, s := range running {
		fmt.Fprintf(w, "- running: %s, reached %s\n", s.Address, s.How())
	}
	if len(running) == 0 {
		fmt.Fprintln(w, "- not running")
	}
	fmt.Fprintf(w, "- Browsers signed in: %d (onlybash web devices)\n", len(list))
	return nil
}
