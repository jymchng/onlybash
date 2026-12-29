package main

import (
	"slices"
	"testing"

	"github.com/jymchng/onlybash/internal/tui"
	"github.com/jymchng/onlybash/internal/web"
)

// What the browser UI does itself are commands that the terminal has.
func TestBrowserCommandsAreTheTerminals(t *testing.T) {
	for _, name := range web.InBrowser() {
		if !slices.ContainsFunc(tui.Commands(), func(c tui.Command) bool { return c.Name == name }) {
			t.Errorf("the terminal has no %s", name)
		}
	}
}
