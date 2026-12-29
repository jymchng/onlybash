package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// themeTokens are the colours a theme's file can set, with Claude Code's names
// and in the order of its documentation. The last of them are moreTokens.
var themeTokens = []struct{ name, what string }{
	{"claude", "the accent: spinner, your prompts' mark"},
	{"inverseText", "text on the accent"},
	{"inactive", "hints, times and other quiet text"},
	{"suggestion", "what is marked in lists, paths and code"},
	{"permission", "goals and questions"},
	{"success", "what went well, added lines"},
	{"error", "errors, removed lines"},
	{"warning", "warnings, auto mode"},
	{"userMessageBackground", "behind your messages"},
	{"promptBorder", "the lines around the prompt"},
	{"planMode", "plan mode in the footer"},
	{"autoAccept", "accept edits in the footer"},
	{"bashBorder", "the lines around a ! command"},
	{"diffAdded", "behind added lines"},
	{"diffRemoved", "behind removed lines"},
}

// moreTokens have no colour of their own in the built-in themes.
var moreTokens = [...]string{"promptBorder", "planMode", "autoAccept", "bashBorder", "diffAdded", "diffRemoved"}

// colour is the place of a token's colour, by its number in themeTokens.
func (t *themeFile) colour(token int) *string {
	if i := token - len(themeTokens) + len(moreTokens); i >= 0 {
		return &t.more[i]
	}
	p := &t.p
	return []*string{&p.accent, &p.onAccent, &p.dim, &p.cyan, &p.goal, &p.green, &p.red, &p.yellow, &p.userBg}[token]
}

// accents are the styles of moreTokens, in a theme that sets one of them.
type accents struct {
	rule, plan, edits, shellRule style
	added, removed               string // begin a background, "" for none
}

func (t *themeFile) accents() *accents {
	if t.more == [len(moreTokens)]string{} {
		return nil
	}
	or := func(i int, other string) style { return coloured(firstNonEmptyStr(t.more[i], other), "") }
	a := &accents{rule: or(0, t.p.dim), plan: or(1, t.p.cyan), edits: or(2, t.p.accent)}
	a.shellRule = coloured(firstNonEmptyStr(t.more[3], t.more[0], t.p.dim), "")
	for i, to := range []*string{&a.added, &a.removed} {
		if c := t.more[4+i]; c != "" {
			*to, _, _ = strings.Cut(lipgloss.NewStyle().Background(lipgloss.Color(c)).Render("x"), "x")
		}
	}
	return a
}

func (t *themeFile) styles() *styles {
	st := buildThemedStyles(t.p)
	st.accents = t.accents()
	return st
}

// behindDiff lays the theme's background behind a drawn line of a patch.
func (st *styles) behindDiff(line, drawn string) string {
	if st.accents == nil || line == "" {
		return drawn
	}
	bg := ""
	switch line[0] {
	case '+':
		bg = st.added
	case '-':
		bg = st.removed
	}
	if bg == "" {
		return drawn
	}
	const off = "\x1b[0m"
	return bg + strings.ReplaceAll(strings.ReplaceAll(drawn, "\x1b[m", off), off, off+bg) + off
}
