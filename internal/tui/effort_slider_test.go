package tui

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/envvar"
)

func TestEffortSlider(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv(envvar.EffortLevel, "")
	m := newModel(plainOpts())
	m.opts.Model = "claude-opus-5-5" // medium by itself
	m.width, m.height = 100, 30
	view := func(w int) string { return stripANSI(m.renderInfoSheet(w)) }
	last := func() string { return stripANSI(m.history[len(m.history)-1]) }
	m.effortCommand("")
	want := []string{
		"  Effort",
		"                   Faster                             Smarter",
		"                   ──────────▲───────────────────────────────      Ultracode  off",
		"                   low     medium     high     xhigh      max      tab to toggle",
		"  ←/→ to adjust · s to use this session only · enter to save · esc to cancel",
	}
	for _, l := range want {
		if v := view(100); !strings.Contains(v, l) {
			t.Fatalf("no %q in\n%s", l, v)
		}
	}
	for _, l := range strings.Split(view(60), "\n") {
		if len([]rune(l)) > 60 {
			t.Fatalf("too wide: %q", l)
		}
	}
	pressInfo(&m, "right", "s")
	if m.info != nil || m.opts.Effort != "high" || !strings.Contains(last(), "Set effort level to high (this session only)") || m.opts.SavedEffort.For(m.opts.Model).Level != "" {
		t.Fatalf("%q %s", m.opts.Effort, last())
	}
	m.effortCommand("")
	pressInfo(&m, "home", "left", "enter")
	if m.opts.Effort != "low" || !strings.Contains(last(), "(saved as your default for") {
		t.Fatalf("%q %s", m.opts.Effort, last())
	}
	n := len(m.history)
	m.effortCommand("")
	pressInfo(&m, "end", "esc")
	if m.info != nil || m.opts.Effort != "low" || len(m.history) == n || !strings.Contains(last(), "⎿  Cancelled") {
		t.Fatalf("esc changed something: %q", m.opts.Effort)
	}
	m.effortCommand("")
	if pressInfo(&m, "tab", "enter"); !m.opts.ultracodeOn() || m.opts.Effort != "low" || !strings.Contains(last(), "Ultracode on (this session only): dynamic workflows on every task. Effort stays low.") {
		t.Fatalf("ultracode: %v %q", m.opts.ultracodeOn(), m.opts.Effort)
	}
	t.Setenv(envvar.EffortLevel, "high") // decided elsewhere: said, not asked
	if m.effortCommand(""); m.info != nil || !strings.Contains(last(), envvar.EffortLevel) {
		t.Fatalf("slider although it is fixed: %s", last())
	}
}
