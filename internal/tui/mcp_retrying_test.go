package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
)

// A failed server that is still tried says so in /mcp and in its page.
func TestMCPRetryingIsShown(t *testing.T) {
	for _, width := range []int{100, 60} {
		m := newModel(plainOpts())
		m.width, m.height = width, 30
		s := mcp.Status{Name: "files", State: mcp.StateFailed, Error: "HTTP 502", Retrying: true}
		if _, text := mcpStateCell(m.styles, s); text != "failed · retrying" {
			t.Error(text)
		}
		m.mcpPanel = &mcpSheet{}
		if page := stripANSI(m.renderMCPPage(s, width)); !strings.Contains(page, "OnlyBash keeps trying in the background. Disable stops") {
			t.Error(page)
		}
	}
}
