package tui

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/editdist"
	"github.com/jymchng/onlybash/internal/i18n"
)

// How the command menu matches what is typed, as Claude Code's documentation
// describes it: a row is marked, and Enter runs it, only when the letters
// start a command's name or alias or a word in it. What is merely alike is
// listed for Tab and the arrows, and Enter then sends the text as it stands.

const (
	matchFull = iota
	matchStart
	matchAliasStart
	matchWord
	matchAlike // the last: not marked
	matchNone
)

// wordSigns separate the words of a name, and may be left out.
const wordSigns = ":_-"

var unsigned = strings.NewReplacer(":", "", "_", "", "-", "")

// matchOf says how letters, in lower case and without the slash, match c.
func matchOf(c *slashCommand, letters string) int {
	if c.is("/" + letters) {
		return matchFull
	}
	best, plain := matchNone, unsigned.Replace(letters)
	if plain == "" {
		return best
	}
	of := func(name string, start int) {
		name = strings.ToLower(strings.TrimPrefix(name, "/"))
		how, bare := matchNone, unsigned.Replace(name)
		switch {
		case strings.HasPrefix(bare, plain):
			how = start
		case startsWord(name, plain):
			how = matchWord
		case strings.Contains(bare, plain), len(plain) > 2 && editdist.Distance(plain, bare) <= 2, len(plain) > 2 && typoAtStart(plain, bare):
			how = matchAlike
		}
		best = min(best, how)
	}
	of(c.Name, matchStart)
	for _, a := range c.Aliases {
		of(a, matchAliasStart)
	}
	return best
}

func startsWord(name, plain string) bool {
	for i := 1; i < len(name); i++ {
		if strings.IndexByte(wordSigns, name[i-1]) >= 0 && strings.HasPrefix(unsigned.Replace(name[i:]), plain) {
			return true
		}
	}
	return false
}

// typoAtStart reports a longer name that starts nearly as typed: /exprt.
func typoAtStart(plain, bare string) bool {
	return len(bare) > len(plain) && utf8.RuneStart(bare[len(plain)]) && editdist.Distance(plain, bare[:len(plain)]) == 1
}

// filterCommands narrows a command list by name, the best matches first.
func filterCommands(all []slashCommand, filter string) []slashCommand {
	letters := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(filter, "/")))
	if letters == "" {
		return all
	}
	var out []slashCommand
	var how []int
	alike := true // only then are those listed that are merely alike
	for i := range all {
		if h := matchOf(&all[i], letters); h != matchNone {
			out, how = append(out, all[i]), append(how, h)
			alike = alike && h == matchAlike
		}
	}
	if !alike {
		n := 0
		for i := range out {
			if how[i] != matchAlike {
				out[n], how[n] = out[i], how[i]
				n++
			}
		}
		out, how = out[:n], how[:n]
	}
	sort.Stable(&byMatch{out, how})
	return out
}

type byMatch struct {
	list []slashCommand
	how  []int
}

func (b *byMatch) Len() int           { return len(b.list) }
func (b *byMatch) Less(i, j int) bool { return b.how[i] < b.how[j] }
func (b *byMatch) Swap(i, j int) {
	b.list[i], b.list[j] = b.list[j], b.list[i]
	b.how[i], b.how[j] = b.how[j], b.how[i]
}

// slashMark is the menu's marked row.
type slashMark struct {
	menuSel int    // -1: no row is marked
	menuFor string // the letters it is for
}

// markTop puts the menu's cursor on the first row for new letters, or on none
// when no name starts with them. An older place is not kept: Enter runs what
// is marked.
func (m *model) markTop(opened bool) {
	filter := m.menuFilter()
	if !opened && filter == m.menuFor {
		return
	}
	m.menuFor, m.menuSel = filter, 0
	letters := strings.ToLower(strings.TrimPrefix(filter, "/"))
	if list := filterSlash(filter, m.skillCmds...); letters != "" && len(list) > 0 && matchOf(&list[0], letters) == matchAlike {
		m.menuSel = -1
	}
}

// noCommandMatches is the menu's line for a name at the start of the prompt
// that nothing is like.
func (m *model) noCommandMatches(width int) string {
	if v := m.input.Value(); len(v) < 2 || v[0] != '/' || strings.ContainsAny(v, " \t") || len(m.pasteHead) > 0 {
		return ""
	}
	return m.styles.dim.Render(truncate("  "+i18n.F("No commands match \"%s\"", m.menuFilter()), max(0, width-1))) + "\n"
}
