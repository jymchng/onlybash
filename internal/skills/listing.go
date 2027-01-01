package skills

import (
	"fmt"
	"sort"
	"strings"
)

// MaxListing bounds the list of skills in the skill tool's description, in
// bytes, so that many skills do not crowd out the conversation.
const MaxListing = 16000

// minListed is the shortest description worth its place.
const minListed = 20

// Listed are the skills that every request names.
func Listed(all []Skill) (list []Skill) {
	for i := range all {
		if s := &all[i]; s.ListedToModel() && s.Folder == "" && s.Paths == "" {
			list = append(list, *s)
		}
	}
	return list
}

// Listing is the list that the model chooses from. It has every name, as in
// Claude Code: a skill that is not in it is never chosen. When the descriptions
// take too much room, the longest are cut, all to the same length. (Claude Code
// leaves out those of the skills used least. Here that would change the tools in
// the middle of a conversation, and the provider's cache would be lost.)
func Listing(list []Skill) (text string, cut int) {
	most := listedLength(list)
	var b strings.Builder
	for i := range list {
		line := list[i].lineWithin(most)
		if line != list[i].ListingLine() {
			cut++
		}
		b.WriteString(line)
	}
	return b.String(), cut
}

// listedLength is how many characters of each description fit, 0 for the names
// alone.
func listedLength(list []Skill) int {
	fits := func(most int) bool {
		size := 0
		for i := range list {
			size += len(list[i].lineWithin(most))
		}
		return size <= MaxListing
	}
	if fits(MaxListed + 1) {
		return MaxListed + 1
	}
	most := sort.Search(MaxListed, func(n int) bool { return !fits(n + 1) })
	if most < minListed {
		return 0
	}
	return most
}

// lineWithin is ListingLine with at most so many characters of description.
func (s *Skill) lineWithin(most int) string {
	if s.Mode == ModeNameOnly || most == 0 {
		return "- " + s.Name + "\n"
	}
	if len(s.Description)+len(s.WhenToUse) <= most {
		return s.fullLine()
	}
	c, whole := *s, len([]rune(s.Description+s.WhenToUse))
	c.Description = oneLine(s.Description, most)
	c.WhenToUse = oneLine(s.WhenToUse, most-len([]rune(c.Description)))
	if len([]rune(c.Description+c.WhenToUse)) < whole {
		if c.WhenToUse != "" {
			c.WhenToUse += "…"
		} else {
			c.Description += "…"
		}
	}
	return c.fullLine()
}

// CutNote says that descriptions do not fit, "" when they all do.
func CutNote(all []Skill) string {
	_, n := Listing(Listed(all))
	return cutNote(n)
}

func cutNote(n int) string {
	if n > 0 {
		return fmt.Sprintf("The descriptions of %d skills are shortened for the model, because all together they are longer than %d characters.", n, MaxListing)
	}
	return ""
}
