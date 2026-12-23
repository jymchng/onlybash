package hooks

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"unicode"
)

// NormalizeInput re-encodes a tool call's arguments so that a hook and the
// tool cannot read them differently: encoding/json takes the last of two
// equal keys and ignores their case, so {"command":"ls","Command":"rm x"}
// runs rm while a script reading .command sees ls. Built-in tools' keys are
// all lower case. Anything that is not an object is returned as it is.
func NormalizeInput(tool string, raw json.RawMessage) json.RawMessage {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return raw
	}
	fields := map[string]any{}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return raw
		}
		key, _ := k.(string)
		if !strings.HasPrefix(tool, "mcp__") {
			key = foldKey(key)
		}
		var v any
		if err := dec.Decode(&v); err != nil {
			return raw
		}
		fields[key] = v
	}
	return encode(fields)
}

// foldKey lower-cases a key by the folding encoding/json uses, which also
// takes ſ for s and the Kelvin sign for k.
func foldKey(key string) string {
	return strings.Map(func(r rune) rune {
		low := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			low = min(low, f)
		}
		return unicode.ToLower(low)
	}, key)
}

func encode(v any) json.RawMessage {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return json.RawMessage("null")
	}
	return bytes.TrimSpace(buf.Bytes())
}

func object(raw json.RawMessage) (map[string]any, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil || m == nil {
		return nil, false
	}
	return m, true
}

func fileTool(tool string) bool {
	return tool == "read" || tool == "view_image" || tool == "write" || tool == "edit"
}

// claudeInput gives a tool's arguments Claude Code's field names.
func claudeInput(tool string, raw json.RawMessage) any {
	m, ok := object(raw)
	if !ok {
		if json.Valid(raw) && len(raw) > 0 {
			return raw
		}
		return map[string]any{}
	}
	if n, ok := m["timeout_seconds"].(json.Number); ok && tool == "bash" {
		if f, err := n.Float64(); err == nil {
			delete(m, "timeout_seconds")
			m["timeout"] = f * 1000
		}
	}
	if p, ok := m["path"]; ok && fileTool(tool) {
		delete(m, "path")
		m["file_path"] = p
	}
	return m
}

// ownInput is claudeInput undone, for a hook's updatedInput.
func ownInput(tool string, raw json.RawMessage) (json.RawMessage, bool) {
	m, ok := object(NormalizeInput(tool, raw))
	if !ok {
		return nil, false
	}
	if n, ok := m["timeout"].(json.Number); ok && tool == "bash" {
		if f, err := n.Float64(); err == nil {
			delete(m, "timeout")
			m["timeout_seconds"] = int64(math.Ceil(f / 1000))
		}
	}
	if p, ok := m["file_path"]; ok && fileTool(tool) {
		delete(m, "file_path")
		m["path"] = p
	}
	return encode(m), true
}
