package tui

import (
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/termtext"
)

// importRow is a file that an instruction file names with @path, from the
// instructions.imports event.
type importRow struct {
	named, from string
	tokens      int
	why         string // why it was not loaded; "" when it was
}

func importRows(data map[string]any) []importRow {
	files, _ := data["files"].([]any)
	var out []importRow
	for _, f := range files {
		row, _ := f.(map[string]any)
		text := func(key string) string {
			s, _ := row[key].(string)
			return termtext.Printable(s)
		}
		tokens, _ := row["tokens"].(float64)
		out = append(out, importRow{text("named"), text("from"), int(tokens), text("not_loaded")})
	}
	return out
}

// ImportsLeftOut is the warning for a run without a person about imports it
// may not load, a line each. A missing file is no reason for one: many an @
// in a text names none.
func ImportsLeftOut(data map[string]any) string {
	var b strings.Builder
	ask := false
	for _, r := range importRows(data) {
		if r.why == "" || r.why == memory.ImportMissing {
			continue
		}
		fmt.Fprintf(&b, "⚠ not loaded: @%s in %s (%s)\n", r.named, r.from, r.why)
		ask = ask || r.why == memory.ImportOutside
	}
	if ask {
		b.WriteString("  To decide about files outside this folder, run in a terminal: onlybash trust\n")
	}
	return b.String()
}
