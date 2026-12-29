package tui

import (
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/runtime"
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

// InstructionsCut is the warning about instruction files that the model gets
// in part or not at all, from the instructions.cut event.
func InstructionsCut(data map[string]any) string {
	files, _ := data["files"].([]any)
	var lines []string
	advice := i18n.T("/memory lists them all.")
	for _, f := range files {
		row, _ := f.(map[string]any)
		path, _ := row["path"].(string)
		why, _ := row["not_loaded"].(string)
		size, _ := row["bytes"].(float64)
		loaded, _ := row["loaded_bytes"].(float64)
		if why == "" || why == runtime.NoRoom {
			advice = i18n.Look(instructionsAdvice)
		}
		lines = append(lines, termtext.Printable(path+": "+memory.CutText(int64(size), int64(loaded), why)))
	}
	if len(lines) == 0 {
		return ""
	}
	return i18n.T("The model does not get all instructions:") + "\n" + strings.Join(lines, "\n") + "\n" + advice
}

var instructionsAdvice = i18n.Mark("Shorten long files, or move what concerns only some files into a rule with paths. /memory lists them all.")

// ImportsLeftOut is the warning for a run without a person about imports it
// may not load, a line each. A missing file is no reason for one: many an @
// in a text names none.
func ImportsLeftOut(data map[string]any) string {
	var b textBuilder
	ask := false
	for _, r := range importRows(data) {
		if r.why == "" || r.why == memory.ImportMissing || r.why == runtime.NoRoom {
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
