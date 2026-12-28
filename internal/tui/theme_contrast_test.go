package tui

import (
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// luminance is WCAG 2's relative luminance of a fixed colour, 16 to 255.
func luminance(t *testing.T, code string) float64 {
	t.Helper()
	n, err := strconv.Atoi(code)
	if err != nil || n < 16 || n > 255 {
		t.Fatalf("colour %q is not a fixed one (16 to 255)", code)
	}
	rgb := [3]int{8 + 10*(n-232), 8 + 10*(n-232), 8 + 10*(n-232)}
	if n < 232 {
		steps := [6]int{0, 95, 135, 175, 215, 255}
		rgb = [3]int{steps[(n-16)/36], steps[(n-16)/6%6], steps[(n-16)%6]}
	}
	l := 0.0
	for i, share := range [3]float64{0.2126, 0.7152, 0.0722} {
		v := float64(rgb[i]) / 255
		if v <= 0.04045 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		l += share * v
	}
	return l
}

// Every colour of a theme has WCAG AA contrast (4.5 to 1) with what is behind
// it, and AAA (7 to 1) in the themes with high contrast. The ANSI themes are the terminal's own colours, which only the terminal
// knows; they must use nothing else.
func TestThemeContrast(t *testing.T) {
	t.Parallel()
	for _, th := range themes {
		p := th.p
		tokens := map[string]string{"goal": p.goal, "accent": p.accent, "dim": p.dim, "cyan": p.cyan,
			"green": p.green, "yellow": p.yellow, "red": p.red}
		if strings.HasSuffix(th.name, "-ansi") {
			for name, c := range tokens {
				if n, err := strconv.Atoi(c); err != nil || n > 15 {
					t.Errorf("%s: %s is %s, not one of the terminal's own colours", th.name, name, c)
				}
			}
			continue
		}
		// Black and the usual dark grey (234 is #1c1c1c), or white.
		grounds, text := []string{"16", "234"}, "252"
		if strings.HasPrefix(th.name, "light") {
			grounds, text = []string{"231"}, "16"
		}
		light, high := strings.HasPrefix(th.name, "light"), strings.HasSuffix(th.name, "-contrast")
		check := func(name, fg, bg string) {
			a, b := luminance(t, fg), luminance(t, bg)
			ratio := (max(a, b) + 0.05) / (min(a, b) + 0.05)
			t.Logf("%-17s %-14s %3s on %3s  %5.2f", th.name, name, fg, bg, ratio)
			least := 4.5
			if high && !(light && fg == "58") { // no darker yellow is a fixed colour
				least = 7
			}
			if ratio < least {
				t.Errorf("%s: %s (%s on %s) has contrast %.2f, less than %.1f", th.name, name, fg, bg, ratio, least)
			}
		}
		for name, c := range tokens {
			for _, bg := range grounds {
				check(name, c, bg)
			}
		}
		for name, c := range agentColours {
			colour := c[0]
			if light {
				colour = c[1]
			}
			if high {
				colour = c[3]
				if light {
					colour = c[4]
				}
			}
			for _, bg := range grounds {
				check("agent "+name, colour, bg)
			}
		}
		check("a message", text, p.userBg)
		check("a message's ❯", p.accent, p.userBg)
		check("a match", p.onAccent, p.accent)
	}
}

// A colour named outside the themes would escape the measurement.
func TestColoursComeFromTheThemes(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	named := regexp.MustCompile(`lipgloss\.Color\("`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if named.Match(b) {
			t.Errorf("%s names a colour: use the theme's styles", f)
		}
	}
}

// The text field has a colour of its own for the text of an empty prompt.
func TestPlaceholderContrast(t *testing.T) {
	m := agentModel()
	was := themeName()
	defer SetTheme(was)
	for _, th := range themes {
		m.showTheme(th.name)
		m.width, m.height = 100, 30
		view := m.View()
		if !strings.Contains(stripANSI(view), defaultPlaceholder) {
			t.Fatalf("no text of an empty prompt:\n%s", view)
		}
		if strings.Contains(view, "38;5;240m") {
			t.Errorf("%s: the text of an empty prompt is not in the theme's colour", th.name)
		}
	}
}
