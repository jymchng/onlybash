package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/envvar"
)

func lookModel(t *testing.T, settings string) model {
	t.Helper()
	m := effortModel(t, settings)
	m.width, m.height = 100, 30
	return m
}

func sliderText(m *model, width int) string { return stripANSI(m.renderInfoSheet(width)) }

// What each choice says below the slider, as in Claude Code.
func TestEffortSliderSays(t *testing.T) {
	m := lookModel(t, "")
	m.effortCommand("")
	pressInfo(&m, "end")
	wantIn(t, sliderText(&m, 200), "May use excessive tokens resulting in long response times or overthinking. Use sparingly for the hardest tasks.",
		"←/→ to adjust · enter to use this session only · esc to cancel")
	pressInfo(&m, "home", "tab")
	wantIn(t, sliderText(&m, 100), "Ultracode  on", "Ultracode: dynamic workflows on every task")
	if strings.Contains(sliderText(&m, 200), "excessive") {
		t.Error("low warns as max does")
	}
	// Narrow: the switch below, in the middle, and the whole hint.
	narrow := sliderText(&m, 60)
	wantIn(t, narrow, "\n                       Ultracode  on", "\n                       tab to toggle", "Faster")
	wantIn(t, strings.Join(strings.Fields(narrow), " "), "s to use this session only · enter to save · esc to cancel")
	small := sliderText(&m, 40)
	wantIn(t, small, "\n                   low ›\n", "Ultracode  on")
	pressInfo(&m, "right")
	wantIn(t, sliderText(&m, 40), "\n               ‹ medium ›\n")
	pressInfo(&m, "end")
	wantIn(t, sliderText(&m, 40), "\n                 ‹ max\n")
	pressInfo(&m, "home")
	for w, text := range map[int]string{60: narrow, 40: small} {
		for _, l := range strings.Split(text, "\n") {
			if len([]rune(l)) > w {
				t.Errorf("wider than %d: %q", w, l)
			}
		}
	}
}

// A level that the model does not take is there and says what it runs as; one
// above the limit is not offered and the limit is named.
func TestEffortSliderHidesNothingWithoutAWord(t *testing.T) {
	m := lookModel(t, `{"providers":{"anthropic":{"api":"anthropic"}}}`)
	m.opts.Model, m.provider = "claude-opus-4-6", "anthropic"
	m.effortCommand("")
	v := m.info.effort
	if strings.Join(v.levels, " ") != "low medium high xhigh max" {
		t.Fatalf("levels %v", v.levels)
	}
	pressInfo(&m, "end", "left")
	if v.levels[v.sel] != "xhigh" || v.takenAs[v.sel] == "xhigh" {
		t.Fatalf("%q taken as %q", v.levels[v.sel], v.takenAs[v.sel])
	}
	wantIn(t, sliderText(&m, 100), "xhigh runs as "+v.takenAs[v.sel]+" on this model.")

	m = lookModel(t, `{"maxEffortLevel":"high"}`)
	m.effortCommand("")
	text := sliderText(&m, 100)
	wantIn(t, text, "Nothing above high: maxEffortLevel")
	if strings.Contains(text, "xhigh") || strings.Contains(text, "Custom") {
		t.Errorf("above the limit:\n%s", text)
	}
	pressInfo(&m, "end", "right", "c")
	if m.info.effort.typing() {
		t.Error("a level of one's own although there is a limit")
	}
}

func TestEffortSliderCustom(t *testing.T) {
	m := lookModel(t, "")
	m.effortCommand("")
	wantIn(t, sliderText(&m, 100), "Custom…")
	pressInfo(&m, "end", "right")
	wantIn(t, sliderText(&m, 100), "Custom: ", "ctrl+s to use this session only")
	pressInfo(&m, "h", "i", "h", "g", "enter") // letters are text here, a slip is asked about
	if m.info == nil {
		t.Fatal("a slip was taken")
	}
	wantIn(t, sliderText(&m, 100), "hihg", "Did you mean high?")
	pressInfo(&m, "ctrl+u", "t", "u", "r", "b", "o", "enter")
	if m.info != nil || m.opts.EffortLevel() != "turbo" {
		t.Fatalf("level %q", m.opts.EffortLevel())
	}
	saved, err := config.LoadEffort(nil)
	if err != nil || saved.For(m.opts.Model).Level != "turbo" {
		t.Fatalf("saved %+v %v", saved.For(m.opts.Model), err)
	}
	// It opens there again, and ctrl+s does not save.
	m.effortCommand("")
	wantIn(t, sliderText(&m, 100), "Custom: turbo")
	pressInfo(&m, "2", "ctrl+s")
	if saved, _ = config.LoadEffort(nil); m.opts.EffortLevel() != "turbo2" || saved.For(m.opts.Model).Level != "turbo" {
		t.Fatalf("level %q, saved %q", m.opts.EffortLevel(), saved.For(m.opts.Model).Level)
	}
	m.effortCommand("")
	pressInfo(&m, "left", "esc")
	if m.info != nil || m.opts.EffortLevel() != "turbo2" {
		t.Fatalf("esc: %q", m.opts.EffortLevel())
	}
}

// A provider whose settings name its levels, none of them its own, has no
// place for one.
func TestEffortTakesOwn(t *testing.T) {
	for efforts, want := range map[string]bool{`["low","high"]`: false, `["low","turbo"]`: true, `[]`: false} {
		home := t.TempDir()
		t.Setenv("ONLYBASH_HOME", home)
		body := `{"providers":{"p":{"api":"openai","baseUrl":"http://127.0.0.1:1/v1","model":"m","reasoning":{"efforts":` + efforts + `}}}}`
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		saved, err := config.LoadEffort(nil)
		if err != nil || saved.TakesOwn("p", "m") != want {
			t.Errorf("%s: %v %v", efforts, saved.TakesOwn("p", "m"), err)
		}
	}
}

func TestEffortAtTheStart(t *testing.T) {
	m := lookModel(t, "")
	m.sayEffortAtStart()
	wantIn(t, m.notice(), "/effort")
	if head := stripANSI(RenderHeader(&m.opts, 100)); strings.Contains(head, "effort") {
		t.Errorf("a level nobody chose:\n%s", head)
	}
	// A change shows it again, a question or a mistake does not.
	for _, c := range [][2]string{{"max", "◈ max · /effort"}, {"ultracode", "◈ max · ultracode · /effort"}, {"ultracode off", "◈ max · /effort"}, {"low --session", "○ low · /effort"}, {"auto", "auto · /effort"}, {"status", ""}, {"hihg", ""}, {"max", "◈ max · /effort"}} {
		if c[1] == "" {
			m.toast = ""
		}
		if effortSaid(&m, c[0]); m.toast != c[1] {
			t.Errorf("after %s: %q, want %q", c[0], m.toast, c[1])
		}
	}
	m.toast = "something else"
	if effortSaid(&m, "max"); m.toast != "something else" {
		t.Errorf("it took the place of a notice: %q", m.toast)
	}
	wantIn(t, stripANSI(RenderHeader(&m.opts, 100)), m.opts.Model+" with max effort")
	effortSaid(&m, "auto")
	if head := stripANSI(RenderHeader(&m.opts, 100)); strings.Contains(head, "effort") {
		t.Errorf("after auto:\n%s", head)
	}
	t.Setenv(envvar.EffortLevel, "low")
	wantIn(t, stripANSI(RenderHeader(&m.opts, 100)), "with low effort")
}

// The notice goes when its time is over, with nobody typing: the program asks to
// be woken then, at the start and after each change.
func TestEffortNoticeEnds(t *testing.T) {
	m := lookModel(t, "")
	if m.effortShownEnds() != nil {
		t.Error("woken for no notice")
	}
	m.sayEffortAtStart()
	m.toastUntil = time.Now().Add(20 * time.Millisecond)
	wake := m.effortShownEnds()
	if wake == nil || m.notice() == "" {
		t.Fatalf("%q would stay", m.notice())
	}
	next, again := m.Update(wake())
	now := next.(model)
	if got := now.notice(); got != "" {
		t.Errorf("still %q", got)
	}
	now.say("another notice")
	if now.effortShownEnds() != nil {
		t.Error("woken for another notice")
	}
	if again != nil && now.effortShownEnds() != nil {
		t.Error("woken again")
	}
}

// Every level is readable in every theme, and has no colour in plain output.
func TestEffortColours(t *testing.T) {
	was := themeName()
	defer SetTheme(was)
	for _, th := range themes {
		SetTheme(th.name)
		for level, letters := range effortColours {
			for n := range letters {
				c := ofTheme(effortColours[level][n])
				if strings.HasSuffix(th.name, "-ansi") {
					if len(c) > 1 && c != "10" && c > "15" {
						t.Errorf("%s %s: %s", th.name, level, c)
					}
					continue
				}
				bg, least := "234", 4.5
				if strings.HasPrefix(th.name, "light") {
					bg, least = "231", 3.0 // Claude Code's own; the text is bold
				}
				if strings.HasSuffix(th.name, "-contrast") {
					least = 7
				}
				a, b := luminance(t, c), luminance(t, bg)
				if r := (max(a, b) + .05) / (min(a, b) + .05); r < least && c != "58" {
					t.Errorf("%s %s %s on %s: %.2f", th.name, level, c, bg, r)
				}
			}
		}
	}
	v := &effortSlider{levels: config.EffortLevels, takenAs: config.EffortLevels}
	if got := v.colour(newStyles(true), 4); got != "max" {
		t.Errorf("plain: %q", got)
	}
}

// Every place that shows the level says the same one, and it is what a turn
// asks for (card #539).
func TestEffortIsTheSameEverywhere(t *testing.T) {
	const none = `{}`
	for name, c := range map[string]struct {
		settings, model, provider, chosen string
		runs                              string   // the level everywhere, "" for the model's own
		offered                           []string // in the slider and in /model
	}{
		"nothing chosen":    {none, "gpt-5.6", "openai", "", "", config.EffortLevels},
		"max":               {none, "gpt-5.6", "openai", "max", "max", config.EffortLevels},
		"saved":             {`{"modelSettings":{"gpt-5.6":{"effortLevel":"xhigh"}}}`, "gpt-5.6", "openai", "", "xhigh", config.EffortLevels},
		"a level of one's":  {none, "gpt-5.6", "openai", "turbo --session", "turbo", config.EffortLevels},
		"the limit":         {`{"maxEffortLevel":"high"}`, "gpt-5.6", "openai", "max", "high", config.EffortLevels[:3]},
		"own and the limit": {`{"maxEffortLevel":"medium"}`, "gpt-5.6", "openai", "turbo --session", "medium", config.EffortLevels[:2]},
		"not that model's":  {`{"providers":{"anthropic":{"api":"anthropic"}}}`, "claude-opus-4-6", "anthropic", "xhigh --session", "high", []string{"low", "medium", "high", "max"}},
	} {
		t.Run(name, func(t *testing.T) {
			m := lookModel(t, c.settings)
			m.opts.Model, m.opts.Provider, m.provider = c.model, c.provider, c.provider
			if c.chosen != "" {
				effortSaid(&m, c.chosen)
			}
			if got := m.effortFor(c.provider, c.model).taken; got != c.runs {
				t.Fatalf("runs at %q, want %q", got, c.runs)
			}
			// The start screen, /status, /effort status and the status line.
			head := strings.Join(strings.Fields(stripANSI(RenderHeader(&m.opts, 100))), " ")
			if want := c.model + " with " + c.runs + " effort"; strings.Contains(head, want) != (c.runs != "") {
				t.Errorf("the start screen: %s", head)
			}
			status := m.effortFor(c.provider, c.model).String()
			wantIn(t, strings.Join(strings.Fields(stripANSI(strings.Join(m.statusTab(), "\n"))), " "), status)
			wantIn(t, status, c.runs)
			wantIn(t, effortSaid(&m, "status"), c.runs)
			level := ""
			if e, ok := m.statusInput("/x")["effort"].(map[string]any); ok {
				level, _ = e["level"].(string)
			}
			if level != c.runs {
				t.Errorf("the status line has %q", level)
			}
			// /model and the slider: where they stand and what they offer.
			m.picker = &modelPicker{}
			if got := m.pickerEffort(c.provider, c.model); got != c.runs {
				t.Errorf("/model stands at %q", got)
			}
			if got := m.pickerLevels(c.provider, c.model); !slices.Equal(got, c.offered) {
				t.Errorf("/model offers %v, want %v", got, c.offered)
			}
			m.picker = nil
			m.effortCommand("")
			var offered []string
			for i, l := range m.info.effort.levels {
				if m.info.effort.takenAs[i] == l {
					offered = append(offered, l)
				}
			}
			if !slices.Equal(offered, c.offered) {
				t.Errorf("the slider offers %v, want %v", offered, c.offered)
			}
			// What a turn asks for, below the limit that holds for it.
			asked := taskMetadata(&m.opts)["effort"]
			if got := config.CappedEffort(c.model, asked, config.EffortCap("", nil)(c.model)); m.opts.SavedEffort.Taken(c.provider, c.model, got) != c.runs {
				t.Errorf("a turn asks for %q", got)
			}
		})
	}
}

// The switch and the level moved at once: one change, one reply. A screen
// reader gets words.
func TestEffortSliderBothAtOnce(t *testing.T) {
	m := lookModel(t, "")
	n := len(m.history)
	m.effortCommand("")
	pressInfo(&m, "end", "tab", "enter")
	if len(m.history) != n+2 || !m.opts.ultracodeOn() || m.opts.Effort != "max" {
		t.Fatalf("%d entries, %v %q", len(m.history)-n, m.opts.ultracodeOn(), m.opts.Effort)
	}
	wantIn(t, strings.Join(strings.Fields(stripANSI(strings.Join(m.history[n:], ""))), " "), "❯ /effort ⎿ Set effort level to max (this session only)", "· Ultracode on")

	m = lookModel(t, "")
	m.opts.ScreenReader = "on"
	said := effortSaid(&m, "")
	if m.info != nil {
		t.Fatal("a slider for a screen reader")
	}
	wantIn(t, said, "Effort level: auto (the provider's default)", "Options: low, medium, high, xhigh, max, auto, status, ultracode [on|off], or one word that your provider knows")
	m.sayEffortAtStart()
	if m.toast != "" {
		t.Errorf("a notice that goes away: %q", m.toast)
	}
}
