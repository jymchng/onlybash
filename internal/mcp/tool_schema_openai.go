package mcp

import (
	"encoding/json"
	"maps"
	"strings"
)

// The input schema of a tool as the OpenAI API takes it. That API too refuses
// the whole request for one schema: with anyOf, oneOf, allOf, enum or not at
// its root, for an object without properties at its root ("object schema
// missing properties") and for a list without items ("array schema missing
// items") at any depth. Property names may have any characters.

// OpenAISchema is StrictSchema for the OpenAI protocol.
func (t *Tool) OpenAISchema() (schema map[string]any, note string, err error) {
	s, changed := withItems(t.InputSchema)
	var notes []string
	for _, word := range []string{"enum", "not"} {
		if s[word] == nil {
			continue
		}
		if b, err := json.Marshal(s[word]); err == nil && len(b) <= maxGroupsText {
			text := "The arguments must be one of these: "
			if word == "not" {
				text = "The arguments must not fit this JSON Schema: "
			}
			notes = append(notes, text+string(b)+".")
		}
		if !changed {
			s, changed = maps.Clone(s), true
		}
		delete(s, word)
	}
	flat, note, err := oneObject(s)
	if err != nil {
		return nil, "", err
	}
	if flat != nil {
		s, changed = flat, true
	}
	if note != "" {
		notes = append(notes, note)
	}
	if s["properties"] == nil {
		s, changed = with(s, "properties", map[string]any{}), true
	}
	if !changed {
		return nil, "", nil
	}
	return s, strings.Join(notes, " "), nil
}

// withItems is the schema s in which every list says what its items are:
// anything, where the server does not. The older form, one schema for each
// place, becomes any of them. The server's own schema is not changed.
func withItems(s map[string]any) (out map[string]any, changed bool) {
	out = s
	set := func(k string, v any) {
		if !changed {
			out, changed = maps.Clone(s), true
		}
		out[k] = v
	}
	switch items := s["items"].(type) {
	case nil:
		if s["type"] == "array" || s["type"] != "object" && typeHas(s["type"], "array") {
			set("items", map[string]any{})
		}
	case []any:
		one := map[string]any{}
		if len(items) > 0 {
			one["anyOf"] = items
		}
		set("items", one)
	}
	for k, v := range out {
		switch metaKinds[k] {
		case "schema":
			if one, ok := v.(map[string]any); ok {
				if one, ok = withItems(one); ok {
					set(k, one)
				}
			}
		case "list":
			list, _ := v.([]any)
			var copied bool
			for i := range list {
				one, _ := list[i].(map[string]any)
				if one, ok := withItems(one); ok {
					if !copied {
						list, copied = append([]any(nil), list...), true
					}
					list[i] = one
				}
			}
			if copied {
				set(k, list)
			}
		case "schemas":
			m, _ := v.(map[string]any)
			var copied bool
			for name, sub := range m {
				one, _ := sub.(map[string]any)
				if one, ok := withItems(one); ok {
					if !copied {
						m, copied = maps.Clone(m), true
					}
					m[name] = one
				}
			}
			if copied {
				set(k, m)
			}
		}
	}
	return out, changed
}

// typeHas reports whether a list of types names kind.
func typeHas(v any, kind string) bool {
	list, _ := v.([]any)
	for _, one := range list {
		if one == kind {
			return true
		}
	}
	return false
}
