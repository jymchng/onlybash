package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/i18n"
)

// The panel's own words are in the catalogue of texts; the plan is the
// agent's.
func TestPlanPanelTexts(t *testing.T) {
	texts, err := i18n.Load("de")
	if err != nil {
		t.Fatal(err)
	}
	m, _ := lastPlanIn(t, 140)
	m, _ = sendLine(t, m, "/plan open")
	v := m.side.plan
	for _, key := range []string{"Plan", m.planKeys(v), "%d comments", " · changed by you", "Comment: %s", "lines %d-%d of %d", "Your comment, then Enter: "} {
		if _, ok := texts[key]; !ok {
			t.Errorf("no text %q", key)
		}
	}
	if !strings.HasSuffix(m.planKeys(v), "tab to go on · ctrl+g to edit · esc to close") || !strings.Contains(stripANSI(m.View()), "↑/↓ choose a line") {
		t.Error(stripANSI(m.View()))
	}
}
