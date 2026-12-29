// Package changelog reads CHANGELOG.md (Keep a Changelog) for people: the
// releases between two versions, counted and laid out for a terminal.
package changelog

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/update"
)

// packed is CHANGELOG.md from its first release on, written by
// scripts/changelog-cut.sh: plain, it takes three times the room and grows with every release.
//
//go:embed releases.md.gz
var packed []byte

// Releases is this build's releases, newest first.
func Releases() []Release {
	return Parse(unpack())
}

func unpack() string {
	r, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil {
		return ""
	}
	text, _ := io.ReadAll(r)
	return string(text)
}

// Release is one version's section.
type Release struct {
	Version, Date string
	Sections      []Section
}

// Section is "Added", "Fixed" and so on. An item's lines after the first are
// its sub-points.
type Section struct {
	Name  string
	Items []string
}

var (
	heading = lazyregexp.New(`^## \[([^\]]+)\](?: - (\S+))?`)
	link    = lazyregexp.New(`\[([^\]]+)\]\([^)]+\)`)
	cards   = lazyregexp.New(` ?\(cards? #[^)]*\)`)
)

// Parse reads the releases, newest first as in the file. What is not in a
// release is left out, as is an empty [Unreleased]. Nothing it returns can
// drive a terminal.
func Parse(text string) []Release {
	var out []Release
	var rel *Release
	for line := range strings.Lines(text) {
		line = strings.TrimRight(clean(line), " ")
		trimmed := strings.TrimLeft(line, " ")
		if m := heading.FindStringSubmatch(line); m != nil {
			out = append(out, Release{Version: m[1], Date: m[2]})
			rel = &out[len(out)-1]
			continue
		}
		if rel == nil || trimmed == "" {
			continue
		}
		if name, ok := strings.CutPrefix(line, "### "); ok {
			rel.Sections = append(rel.Sections, Section{Name: name})
			continue
		}
		item, bullet := strings.CutPrefix(trimmed, "- ")
		if len(rel.Sections) == 0 {
			rel.Sections = []Section{{Name: "Changed"}}
		}
		sec := &rel.Sections[len(rel.Sections)-1]
		switch n := len(sec.Items) - 1; {
		case bullet && trimmed == line || n < 0:
			sec.Items = append(sec.Items, item)
		case bullet:
			sec.Items[n] += "\n" + item
		default: // the text goes on
			sec.Items[n] += " " + trimmed
		}
	}
	kept := out[:0]
	for _, r := range out {
		if len(r.Sections) == 0 {
			continue
		}
		for _, s := range r.Sections {
			for i, it := range s.Items {
				s.Items[i] = cards.ReplaceAllString(link.ReplaceAllString(it, "$1"), "")
			}
		}
		kept = append(kept, r)
	}
	return kept
}

// clean drops what a terminal would act on or not show.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case !unicode.IsPrint(r):
			return -1
		}
		return r
	}, s)
}

// Between is the releases after from up to and including to.
func Between(all []Release, from, to string) []Release {
	var out []Release
	for _, r := range all {
		if update.Newer(r.Version, from) && !update.Newer(r.Version, to) {
			out = append(out, r)
		}
	}
	return out
}

// Counts are the new features, fixes, security fixes and other changes that
// releases bring.
func Counts(rs ...Release) (n [4]int) {
	for _, r := range rs {
		for _, s := range r.Sections {
			k := 3
			switch s.Name {
			case "Added":
				k = 0
			case "Fixed":
				k = 1
			case "Security":
				k = 2
			}
			n[k] += len(s.Items)
		}
	}
	return n
}

// Summary says them: "3 features, 12 fixes, 1 security fix, 4 other changes".
func Summary(rs ...Release) string {
	kinds := [4][2]string{{"feature", "features"}, {"fix", "fixes"}, {"security fix", "security fixes"}, {"other change", "other changes"}}
	var parts []string
	for k, n := range Counts(rs...) {
		switch n {
		case 0:
		case 1:
			parts = append(parts, "1 "+kinds[k][0])
		default:
			parts = append(parts, fmt.Sprintf("%d %s", n, kinds[k][1]))
		}
	}
	return strings.Join(parts, ", ")
}

// Title is an item's first sentence: its bold lead, or the text up to the
// first full stop.
func Title(item string) string {
	item, _, _ = strings.Cut(item, "\n")
	if rest, ok := strings.CutPrefix(item, "**"); ok {
		if lead, _, ok := strings.Cut(rest, "**"); ok {
			return lead
		}
	}
	if i := strings.Index(item, ". "); i > 0 {
		item = item[:i+1]
	}
	return strings.ReplaceAll(item, "**", "")
}

// Lines lays a release out in width columns, without its version. brief
// keeps each item's title only.
func Lines(r Release, width int, brief bool) []string {
	width = max(20, width)
	var out []string
	add := func(first, text string) {
		rest := strings.Repeat(" ", ansi.StringWidth(first))
		for i, l := range strings.Split(ansi.Wrap(text, max(10, width-len(rest)), "/"), "\n") {
			l = strings.TrimRight(l, " ")
			if i == 0 {
				out = append(out, first+l)
			} else {
				out = append(out, rest+strings.TrimLeft(l, " "))
			}
		}
	}
	for _, s := range r.Sections {
		out = append(out, s.Name)
		for _, it := range s.Items {
			if brief {
				add("  - ", Title(it))
				continue
			}
			for i, part := range strings.Split(strings.ReplaceAll(it, "**", ""), "\n") {
				if i == 0 {
					add("  - ", part)
				} else {
					add("    - ", part)
				}
			}
		}
	}
	return out
}
