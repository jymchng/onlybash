package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

// Card #539: an OpenAI-shaped provider gets every level, and a word of its own
// as it was typed. max and --session last for the session, the word is saved.
func TestEffortOfOnesOwn(t *testing.T) {
	m := effortModel(t, "")
	wantIn(t, effortSaid(&m, "max"), "max")
	if e := m.effortFor(m.provider, m.opts.Model); e.taken != "max" {
		t.Fatalf("max runs as %q", e.taken)
	}
	wantIn(t, effortSaid(&m, "Turbo --session"), "Turbo")
	if got := taskMetadata(&m.opts)["effort"]; got != "Turbo" {
		t.Fatalf("this session carries %q", got)
	}
	if got := ptr(nextStart(t)).opts.EffortLevel(); got != "" {
		t.Fatalf("--session saved %q", got)
	}
	wantIn(t, effortSaid(&m, "Turbo"), "saved")
	if got := ptr(nextStart(t)).opts.EffortLevel(); got != "Turbo" {
		t.Fatalf("the next session has %q", got)
	}
	// A slip changes nothing, a sentence neither.
	wantIn(t, effortSaid(&m, "hihg"), "Did you mean high?")
	wantIn(t, effortSaid(&m, "very high please"), "Unknown option: very high please. Options: low, medium, high, xhigh, max, auto, status, ultracode [on|off], or one word")
	if got := m.opts.EffortLevel(); got != "Turbo" {
		t.Fatalf("now %q", got)
	}
	m.stepEffort(1) // from a level without a rank: from the middle
	if got := m.opts.EffortLevel(); got != "high" {
		t.Fatalf("shift+up gave %q", got)
	}
	t.Setenv("ONLYBASH_EFFORT_LEVEL", "minimal")
	wantIn(t, effortSaid(&m, "status"), "Current effort level: minimal (A level of your own", "from: ONLYBASH_EFFORT_LEVEL")
}

// With a limit it is not sent, and that is said.
func TestEffortOfOnesOwnAndTheLimit(t *testing.T) {
	m := effortModel(t, `{"maxEffortLevel":"medium"}`)
	wantIn(t, effortSaid(&m, "turbo --session"), "turbo (chosen in this session), which runs as medium: maxEffortLevel is set")
	m = effortModel(t, `{"maxEffortLevel":"high"}`)
	wantIn(t, effortSaid(&m, "turbo --session"), "which runs as high: maxEffortLevel is set")
	m = effortModel(t, `{"providers":{"openai":{"reasoning":{"efforts":["max"]}}}}`)
	wantIn(t, effortSaid(&m, "turbo --session"), "but this model does not take it, so none is sent")
}

// A limit that comes while the program runs is what the next turn is held to.
func TestLimitSetFromOutside(t *testing.T) {
	m := effortModel(t, "")
	effortSaid(&m, "xhigh --session")
	wantIn(t, effortSaid(&m, "status"), "xhigh (chosen in this session)")
	if err := os.WriteFile(filepath.Join(os.Getenv("ONLYBASH_HOME"), "settings.json"), []byte(`{"maxEffortLevel":"medium"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	wantIn(t, effortSaid(&m, "status"), "xhigh (chosen in this session), which runs as medium")
	m.openInfo("Status")
	wantIn(t, stripANSI(strings.Join(m.statusTab(), "\n")), "which runs as medium")
}

func TestEffortRefusedLevelNotice(t *testing.T) {
	for want, data := range map[string]map[string]any{
		"gw does not take effort max for m1. It takes low, high. So it runs at high for now.":                                                  {"provider": "gw", "model": "m1", "effort": "max", "reason": "level", "used": "high", "takes": []any{"low", "high"}},
		"gw does not take effort turbo for m1. So none is sent for now.":                                                                       {"provider": "gw", "model": "m1", "effort": "turbo", "reason": "level"},
		"gw does not take effort low for m1. So none is sent for now. The model runs at its default, which may be above maxEffortLevel (low).": {"provider": "gw", "model": "m1", "effort": "low", "reason": "level", "limit": "low"},
		"config set providers.gw.reasoning.efforts '[]' The model runs at its default, which may be above maxEffortLevel (low).":               {"provider": "gw", "model": "m1", "effort": "low", "limit": "low"},
		"effort turbo is not sent: maxEffortLevel is medium, and no level of your own passes a limit. The model runs at medium.":               {"provider": "gw", "model": "m1", "effort": "turbo", "reason": "limit", "limit": "medium", "used": "medium"},
	} {
		m := newModel(plainOpts())
		m.width = 60
		n := len(m.history)
		mm, _ := m.handleEvent(&core.Event{Type: "model.effort_off", Data: data})
		out, _ := mm.expandErrors(strings.Join(mm.history[n:], ""))
		wantIn(t, strings.Join(strings.Fields(stripANSI(out)), " "), want)
	}
}
