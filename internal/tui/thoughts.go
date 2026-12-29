package tui

import "strings"

// thoughts is the text of an answer's reasoning in the transcript: what a
// provider sent beside the answer, or what is in the thinking blocks that go
// back to it (reasoning.replay "thinking").
func thoughts(reasoning any) string {
	r, _ := reasoning.(map[string]any)
	for _, k := range []string{"summary", "text"} {
		if s := strings.TrimSpace(str(r[k])); s != "" {
			return s
		}
	}
	blocks, _ := r["native"].([]any)
	var out []string
	for _, b := range blocks {
		if b, _ := b.(map[string]any); str(b["type"]) == "thinking" && strings.TrimSpace(str(b["thinking"])) != "" {
			out = append(out, strings.TrimSpace(str(b["thinking"])))
		}
	}
	return strings.Join(out, "\n\n")
}
