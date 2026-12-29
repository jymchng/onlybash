package tui

// The changes of a command, under it (card #483): live from its tool.end
// event, and in the transcript view and after a resume from the transcript.

import (
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// changedShown is how many lines of a command's changes the conversation
// shows; the transcript view has all that were kept.
const changedShown = 20

// changesBlock draws the field "changes" for a history entry of that width, at
// most limit lines of patches, or all with 0, which are not cut to the window
// either; "" when there is none.
func changesBlock(o *Options, v any, limit, width int) string {
	c, _ := v.(map[string]any)
	files, _ := c["files"].([]any)
	if len(files) == 0 {
		return ""
	}
	st, room := stylesFor(o), max(10, min(width-7, previewCells))
	var b textBuilder
	write := func(s string) {
		if s = resultIndent + s; width == flowWidth && limit > 0 {
			s = clipLine(s)
		}
		b.WriteString(s + "\n")
	}
	num := func(m map[string]any, key string) int { n, _ := m[key].(float64); return int(n) }
	shown, left := 0, 0
	for _, v := range files {
		f, _ := v.(map[string]any)
		counts := fmt.Sprintf(" (+%d -%d)", num(f, "added"), num(f, "removed"))
		what := "Changed "
		switch f["state"] {
		case "created":
			what = "Created "
		case "deleted":
			what = "Deleted "
		}
		write(st.dim.Render(what + fitWidth(shownText(str(f["path"])), max(8, room-len(what)-len(counts))) + counts))
		lines := anyStrings(f["lines"])
		left += num(f, "cut")
		at, was := 0, 0 // the line numbers now and before
		for i, l := range lines {
			if strings.HasPrefix(l, "@@ ") {
				_, _ = fmt.Sscanf(l, "@@ -%d", &was)
				if _, now, ok := strings.Cut(l, " +"); ok {
					_, _ = fmt.Sscanf(now, "%d", &at)
				}
				if i > 0 && (limit == 0 || shown < limit) {
					write(st.dim.Render("   ⋮"))
				}
				continue
			}
			if limit > 0 && shown >= limit {
				left++
				continue
			}
			shown++
			sign, text := " ", l
			if l != "" {
				sign, text = l[:1], l[1:]
			}
			text = fitWidth(termtext.Printable(strings.ReplaceAll(strings.TrimSuffix(text, "\r"), "\t", "    ")), room-7)
			switch sign {
			case "+":
				write(st.green.Render(fmt.Sprintf("%4d + %s", at, text)))
				at++
			case "-":
				write(st.red.Render(fmt.Sprintf("%4d - %s", was, text)))
				was++
			case `\`:
				write(st.dim.Render("     " + text))
			default:
				write(st.dim.Render(fmt.Sprintf("%4d   %s", at, text)))
				at, was = at+1, was+1
			}
		}
	}
	if left > 0 {
		more := i18n.N(left, "… +%d line", "… +%d lines")
		if limit > 0 && !o.Plain {
			more += i18n.T(" (ctrl+o to see them)")
		}
		write(st.dim.Render(more))
	}
	if n := num(c, "more"); n > 0 {
		write(st.dim.Render(i18n.N(n, "… and %d more file changed (/diff)", "… and %d more files changed (/diff)")))
	}
	if c["shared"] == true {
		write(st.dim.Render(i18n.T("Another command ran meanwhile: some of it may be that one's.")))
	}
	return b.String()
}
