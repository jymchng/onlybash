package export

import (
	"encoding/json"
	"fmt"
	"strings"
)

// LeftOut says what OnlyBash did not keep of a tool's result when the call
// ended, a line each, or "". The result has a note where the gap is, which is
// easy to miss in long output, and which an export may cut away.
func LeftOut(result string) string {
	var r struct {
		Stdout    int64  `json:"stdout_bytes_omitted"`
		Stderr    int64  `json:"stderr_bytes_omitted"`
		Path      string `json:"output_path"`
		Truncated bool   `json:"truncated"`
		Bytes     int64  `json:"bytes_omitted"`
	}
	if !strings.Contains(result, "bytes_omitted") || json.Unmarshal([]byte(result), &r) != nil {
		return ""
	}
	var parts []string
	for _, p := range []struct {
		n    int64
		name string
	}{{r.Stdout, "stdout"}, {r.Stderr, "stderr"}} {
		if p.n > 0 {
			parts = append(parts, Size(p.n)+" of "+p.name)
		}
	}
	if len(parts) == 0 && r.Truncated && r.Bytes > 0 {
		parts = append(parts, Size(r.Bytes)+" of the result")
	}
	if len(parts) == 0 {
		return ""
	}
	text := fmt.Sprintf("[Not in the conversation: %s, from the middle.", strings.Join(parts, " and "))
	if r.Path != "" {
		text += " The whole output was written to " + strings.TrimSpace(clean(r.Path)) + "."
	}
	return text + "]"
}
