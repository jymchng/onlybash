package tui

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
)

func TestWorkingLineSettings(t *testing.T) {
	off := false
	o := plainOpts()
	o.Screen = &config.Settings{SpinnerVerbs: &config.SpinnerVerbs{Mode: "replace", Verbs: []string{"Kneading"}}, SpinnerTipsEnabled: &off, ShowTurnDuration: &off}
	m := newModel(o)
	m.width = 100
	m.startTurn()
	if v := m.liveView(); !strings.Contains(v, "Kneading…") || strings.Contains(v, "⎿") {
		t.Errorf("working line %q", v)
	}
	m.hooksOf = "Stop"
	if v := m.liveView(); !strings.Contains(v, "Running the Stop hooks") {
		t.Errorf("the notice is gone: %q", v)
	}
	if s := renderTurnEnd(&Options{Plain: true}, "18:05", "Brewed", 23*time.Second, 5, 0); s != "\n✻ Brewed for 23s · done 18:05 · 5 tokens\n\n" {
		t.Errorf("the end of a turn: %q", s)
	}
	if s := RenderCost(&o, "Brewed", time.Second, 5, 0); s != "" {
		t.Errorf("turn duration %q", s)
	}
	o.Screen.SpinnerVerbs.Verbs = nil
	if v := o.randomVerb(); v == "" {
		t.Error("an empty list leaves no verb")
	}
	o.Screen.SpinnerVerbs = &config.SpinnerVerbs{Verbs: []string{"Kneading"}}
	seen := map[string]bool{}
	for range 5000 {
		seen[o.randomVerb()] = true
	}
	if !seen["Kneading"] || len(seen) < 3 {
		t.Errorf("appended verbs: %v", seen)
	}
}

func TestClock(t *testing.T) {
	at := time.Date(2025, 3, 7, 18, 5, 9, 0, time.UTC)
	for _, c := range []struct{ format, zone, want string }{
		{"", "UTC", "7 Mar 18:05"},
		{"24-hour", "UTC", "7 Mar 18:05"},
		{"12-hour", "UTC", "7 Mar 6:05 PM"},
		{"24-hour-utc", "Asia/Tokyo", "7 Mar 18:05Z"},
		{"%Y-%m-%d %H:%M", "UTC", "2025-03-07 18:05"},
		{"%I.%M %p Jan 100%% %Q %", "UTC", "06.05 PM Jan 100% %Q %"},
	} {
		o := Options{Screen: &config.Settings{TimeFormat: c.format, TimeZone: c.zone}}
		if got := o.clock(at); got != c.want {
			t.Errorf("%q in %s: %q, want %q", c.format, c.zone, got, c.want)
		}
	}
}

func TestProgressBar(t *testing.T) {
	for env, want := range map[string]bool{
		"TERM_PROGRAM=ghostty TERM_PROGRAM_VERSION=1.2.0": true, "TERM_PROGRAM=ghostty TERM_PROGRAM_VERSION=1.1.3": false,
		"TERM_PROGRAM=iTerm.app TERM_PROGRAM_VERSION=3.6.6": true, "TERM_PROGRAM=iTerm.app TERM_PROGRAM_VERSION=3.6.10beta": true,
		"TERM_PROGRAM=iTerm.app TERM_PROGRAM_VERSION=3.5.14": false, "ConEmuANSI=ON": true, "TERM_PROGRAM=vscode": false, "": false,
		"TERM_PROGRAM=ghostty TERM_PROGRAM_VERSION=1.3.0 TMUX=x": false,
	} {
		get := func(name string) string {
			for _, kv := range strings.Fields(env) {
				if k, v, _ := strings.Cut(kv, "="); k == name {
					return v
				}
			}
			return ""
		}
		if got := progressTerminal(get); got != want {
			t.Errorf("%s: %v", env, got)
		}
	}
	var out bytes.Buffer
	o := plainOpts()
	o.Out = &out
	m := newModel(o)
	m.progressBar = true
	m.running = true
	m.showProgress()()
	if m.showProgress() != nil {
		t.Error("said twice")
	}
	m.running = false
	m.showProgress()()
	if out.String() != "\x1b]9;4;3\a\x1b]9;4;0\a" {
		t.Errorf("wrote %q", out.String())
	}
}

func TestEmoji(t *testing.T) {
	typed := func(m model, text string) model { return typeKeys(m, strings.Split(text, "")...) }
	fresh := func() model {
		m := newModel(plainOpts())
		m.width, m.height = 100, 30
		return m
	}
	m := typed(fresh(), "I :heart:")
	if m.input.Value() != "I ❤️" {
		t.Errorf("prompt %q", m.input.Value())
	}
	if m = typed(m, " 10:30: a::b: :nosuchname:"); m.input.Value() != "I ❤️ 10:30: a::b: :nosuchname:" {
		t.Errorf("prompt %q", m.input.Value())
	}
	if m = typed(fresh(), ":h"); m.mentionOpen {
		t.Error("the menu is open after one letter")
	}
	m = typed(m, "ear")
	if v := stripANSI(m.View()); !m.mentionOpen || !strings.Contains(v, ":heart:") || !strings.Contains(v, ":orange_heart:") {
		t.Errorf("no menu:\n%s", v)
	}
	if m = pressAll(t, m, "enter"); m.input.Value() != "❤️" || m.running {
		t.Errorf("enter took %q", m.input.Value())
	}
	off := false
	m = fresh()
	m.opts.Screen = &config.Settings{EmojiCompletionEnabled: &off}
	if m = typed(m, ":heart:"); m.input.Value() != ":heart:" || strings.Contains(stripANSI(m.View()), ":orange_heart:") {
		t.Errorf("off, prompt %q", m.input.Value())
	}
}
