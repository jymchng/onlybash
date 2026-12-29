package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
)

func signInKeys(t *testing.T, w, h int, keys ...tea.KeyMsg) *signInDialog {
	t.Helper()
	d := newSignInDialog(lipgloss.NewRenderer(io.Discard))
	d.Update(tea.WindowSizeMsg{Width: w, Height: h})
	for _, k := range keys {
		d.Update(k)
	}
	return d
}

// The first start asks how to sign in: arrows and enter, or a digit.
func TestSignInDialog(t *testing.T) {
	down, enter := tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEnter}
	if d := signInKeys(t, 80, 24, enter); d.chosen == nil || d.chosen.provider != "codex" {
		t.Errorf("enter took %+v", d.chosen)
	}
	if d := signInKeys(t, 80, 24, down, enter); d.chosen == nil || d.chosen.provider != "anthropic" {
		t.Errorf("down and enter took %+v", d.chosen)
	}
	if d := signInKeys(t, 80, 24, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")}); d.chosen == nil || d.chosen.provider != "openai" {
		t.Errorf("3 took %+v", d.chosen)
	}
	if d := signInKeys(t, 80, 24, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("explain 1")}, tea.KeyMsg{Type: tea.KeyEsc}); d.chosen != nil {
		t.Errorf("text and esc took %+v", d.chosen)
	}
	for _, size := range [][2]int{{160, 50}, {60, 20}, {40, 8}, {24, 6}} {
		lines := strings.Split(signInKeys(t, size[0], size[1]).View(), "\n")
		if len(lines) > size[1] || !strings.Contains(strings.Join(lines, "\n"), "❯ 1. ChatGPT account") {
			t.Errorf("%v: %d lines:\n%s", size, len(lines), strings.Join(lines, "\n"))
		}
		for _, l := range lines {
			if ansi.StringWidth(l) > size[0] {
				t.Errorf("%v: too wide: %q", size, l)
			}
		}
	}
	for _, c := range signInChoices[:len(signInChoices)-1] {
		if c.provider != "codex" {
			if _, ok := config.BuiltinSettings().Providers[c.provider]; !ok {
				t.Errorf("no provider %s", c.provider)
			}
		}
	}
}

func TestFirstSignIn(t *testing.T) {
	freshHome(t)
	old := askSignIn
	t.Cleanup(func() { askSignIn = old })
	answer := func(c *signInChoice, err error) {
		askSignIn = func(io.Reader, *os.File) (*signInChoice, error) { return c, err }
	}
	var out, errOut strings.Builder
	answer(nil, nil)
	if code, done := firstSignIn(nil, nil, &out, &errOut); code >= 0 || done {
		t.Errorf("esc: %d %v", code, done)
	}
	answer(nil, errors.New("no screen"))
	if code, done := firstSignIn(nil, nil, &out, &errOut); code >= 0 || done {
		t.Errorf("no screen: %d %v", code, done)
	}
	answer(&signInChoices[len(signInChoices)-1], nil)
	if code, done := firstSignIn(nil, nil, &out, &errOut); code != exitOK || done || !strings.Contains(out.String(), "openrouter") || !strings.Contains(out.String(), "onlybash auth login NAME") {
		t.Errorf("another provider: %d %v %s", code, done, out.String())
	}
}

// The conversation that opens after the question uses what the person chose,
// although the settings were read before (card #510).
func TestFirstSignInCountsAtOnce(t *testing.T) {
	freshHome(t)
	loadedConfig = sync.OnceValue(readConfig) // as in the program; freshHome's reads anew each time
	old := askSignIn
	t.Cleanup(func() { askSignIn = old })
	stdin := os.Stdin
	t.Cleanup(func() { os.Stdin = stdin })
	if got := defaultProvider(); got != "anthropic" {
		t.Fatalf("before: %s", got)
	}
	askSignIn = func(io.Reader, *os.File) (*signInChoice, error) { return &signInChoices[2], nil }
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	_, _ = w.WriteString("sk-one\n")
	_ = w.Close()
	os.Stdin = r
	var out, errOut strings.Builder
	if code, done := firstSignIn(nil, nil, &out, &errOut); code != exitOK || !done {
		t.Fatalf("%d %v %s", code, done, errOut.String())
	}
	if got := defaultProvider(); got != "openai" {
		t.Errorf("signed in to openai, and the conversation opens with %s", got)
	}
}

// With several keys the question is which one counts, not how to sign in.
func TestNoSignInQuestionWithKeys(t *testing.T) {
	freshHome(t)
	load := func() *config.Config {
		t.Helper()
		cfg, err := config.Load()
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	if c := load(); !c.NoSignIn() {
		t.Error("nothing is set up, and it does not ask")
	}
	for _, name := range []string{"groq", "mistral"} {
		if code, _, errOut := run("auth", "login", name, "--key", "k-"+name); code != exitOK {
			t.Fatal(errOut)
		}
	}
	if c := load(); !c.NothingSetUp() || c.NoSignIn() {
		t.Errorf("two keys: nothing set up %v, asks %v", c.NothingSetUp(), c.NoSignIn())
	}
}
