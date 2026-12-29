package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/config"
)

func TestSpellcheck(t *testing.T) {
	const pen = "\x1b[4m"
	o := plainOpts()
	if m := newModel(o); m.spelling != nil {
		t.Fatal("on without the setting")
	}
	o.Plain = false
	o.Screen = &config.Settings{Spellcheck: &config.Spellcheck{Enabled: true, Color: "yellow"}}
	m := newModel(o)
	if m.spelling == nil {
		t.Fatal("off")
	}
	m.width, m.height = 60, 20
	m.spelling.unknown = map[string]bool{"teh": true, "wrod": true, "the": false}
	m.spelling.pen = pen
	marked := func(text string, pos int, width int) string {
		t.Helper()
		m.input.SetValue(text)
		m.input.SetCursor(pos)
		texts, _, _ := wrapWithCursor(text, 0, width)
		rows := append([]string(nil), texts...)
		rows[0] = m.input.Prompt + rows[0]
		out := strings.Join(m.underline(rows, 0, text, texts), "|")
		if plain := ansi.Strip(out); plain != strings.Join(rows, "|") {
			t.Errorf("the text changed: %q", plain)
		}
		return strings.TrimPrefix(strings.NewReplacer(pen, "<", "\x1b[0m", ">").Replace(out), m.input.Prompt)
	}
	for _, c := range []struct {
		text  string
		pos   int
		width int
		want  string
	}{
		{"the teh wrod end", 16, 50, "the <teh> <wrod> end"},
		{"the teh", 7, 50, "the teh"}, // still being typed
		{"the teh ", 8, 50, "the <teh> "},
		{"teh 日本 teh x", 0, 50, "<teh> 日本 <teh> x"},
		{"see teh code and wrod x", 0, 10, "see <teh> |code and |<wrod> x"},
		{"`teh` /wrod teh.go", 0, 50, "`teh` /wrod teh.go"},
	} {
		if got := marked(c.text, c.pos, c.width); got != c.want {
			t.Errorf("%q: %q, not %q", c.text, got, c.want)
		}
	}
	m.shellMode = true
	if got := marked("teh x", 0, 50); got != "teh x" {
		t.Errorf("in shell mode: %q", got)
	}
	m.shellMode = false
	if got := penOver("a \x1b[7mb\x1b[0mc d", pen, 2, 4); got != "a \x1b[7m"+pen+"b\x1b[0m"+pen+"c\x1b[0m d" {
		t.Errorf("with the cursor in it: %q", got)
	}

	// Two failures in a row, or three times too slow, end it.
	m.spelling.fails = 0
	m.spelled(spelledMsg{words: []string{"a"}, err: errors.New("no dictionary")})
	m.spelled(spelledMsg{words: []string{"b"}, unknown: []string{"b"}})
	m.spelled(spelledMsg{words: []string{"a"}, err: errors.New("no dictionary")})
	if m.spelling.off || !m.spelling.unknown["b"] {
		t.Errorf("%+v", m.spelling)
	}
	if m.spelled(spelledMsg{err: errors.New("no dictionary")}); !m.spelling.off || !strings.Contains(m.toast, "no dictionary") {
		t.Errorf("%+v %q", m.spelling, m.toast)
	}
	m.spelling.off = false
	for range 3 {
		m.spelled(spelledMsg{err: context.DeadlineExceeded})
	}
	if !m.spelling.off || m.checkSpelling() != nil {
		t.Errorf("%+v", m.spelling)
	}
}

// Without a checker that is said once, and typing goes on.
func TestSpellcheckWithoutAProgram(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	o := plainOpts()
	o.Plain = false
	o.Screen = &config.Settings{Spellcheck: &config.Spellcheck{Enabled: true}}
	m := newModel(o)
	m.input.SetValue("teh ")
	m.input.SetCursor(4)
	if m.checkSpelling() != nil || !m.spelling.off || !strings.Contains(m.toast, "is not installed") {
		t.Errorf("%+v %q", m.spelling, m.toast)
	}
}
