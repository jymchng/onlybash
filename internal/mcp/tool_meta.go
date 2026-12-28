package mcp

import (
	"encoding/json"
	"maps"
	"strings"
)

// NeedsPerson reports whether the tool wants a person's yes for every call,
// as Claude Code's "anthropic/requiresUserInteraction" says.
func (t *Tool) NeedsPerson() bool {
	var meta map[string]json.RawMessage
	_ = json.Unmarshal(t.Meta, &meta)
	return string(meta["anthropic/requiresUserInteraction"]) == "true"
}

// Scopes are OAuth scopes: a list, or Claude Code's text with spaces between
// them.
type Scopes []string

// UnmarshalJSON reads either form.
func (s *Scopes) UnmarshalJSON(b []byte) error {
	var text string
	if json.Unmarshal(b, &text) == nil {
		*s = strings.Fields(text)
		return nil
	}
	return json.Unmarshal(b, (*[]string)(s))
}

// projectEnv is env with the project's folder, which a server on this machine
// cannot tell from its working folder when the entry has a "cwd". A value of
// the entry's own stays.
func projectEnv(env map[string]string, dir string) map[string]string {
	out := map[string]string{"CLAUDE_PROJECT_DIR": dir, "ONLYBASH_PROJECT_DIR": dir}
	maps.Copy(out, env)
	return out
}
