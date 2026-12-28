package runtime

import (
	"strings"

	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/memory"
)

// maxCompactSection bounds what one file's section adds to the prompt.
const maxCompactSection = 8_000

var compactHeading = lazyregexp.New(`(?i)^(#{1,6})\s+(?:compact|compaction)\s+instructions\s*:?\s*#*$`)

// compactSection is what the sections "Compact instructions" of the
// instruction files say, as Claude Code documents them: under a heading of that
// name, up to the next one of the same or a higher level.
func compactSection(files []memory.Loaded) string {
	var found []string
	for _, f := range files {
		if f.Why != "" {
			continue
		}
		var b strings.Builder
		level, fenced := 0, false
		for line := range strings.Lines(f.Text) {
			text := strings.TrimSpace(line)
			if strings.HasPrefix(text, "```") {
				fenced = !fenced
			}
			if !fenced && strings.HasPrefix(text, "#") {
				if m := compactHeading.FindStringSubmatch(text); m != nil {
					level = len(m[1])
					continue
				}
				if n := len(text) - len(strings.TrimLeft(text, "#")); level > 0 && n <= level && strings.HasPrefix(text[n:], " ") {
					level = 0
				}
			}
			if level > 0 {
				b.WriteString(line)
			}
		}
		if s := strings.TrimSpace(b.String()); s != "" {
			found = append(found, clipMiddle(s, maxCompactSection))
		}
	}
	return strings.Join(found, "\n\n")
}
