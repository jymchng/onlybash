package config

// Bringing over the settings of a person who used Claude Code (/import): one
// key at a time, checked as if the person had set it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// SettingEdit is a value for a key, whose parts Key has.
type SettingEdit struct {
	Key   []string        `json:"key"`
	Value json.RawMessage `json:"value"`
	// Merge adds a list's entries to those that are there, and an object's
	// lists to the ones of the same name. Without it another value that is there stays.
	Merge bool `json:"merge"`
}

// ErrOtherValue says that a setting has another value already.
var ErrOtherValue = errors.New("another value is there")

// UsedSetting is a value for a key without the parts that this version does not
// know, and the names of all parts that OnlyBash does nothing with, or the key
// itself. An error says why no settings file can hold it.
func UsedSetting(key string, value json.RawMessage) (known json.RawMessage, unused []string, err error) {
	data, err := json.Marshal(map[string]json.RawMessage{key: value})
	if err != nil {
		return nil, nil, err
	}
	var s Settings
	if err := decodeKnown(data, &s); err != nil {
		return nil, nil, err
	}
	if len(s.unknown) > 0 {
		all := map[string]any{}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if err := dec.Decode(&all); err != nil {
			return nil, nil, err
		}
		for _, k := range s.unknown {
			if k.path == key || !without(all, k.path) {
				return nil, nil, unknownKeysError(s.unknown)
			}
			unused = append(unused, k.path)
		}
		value = encodeValue(all[key])
	}
	if bad := s.Check(); len(bad) > 0 {
		return nil, nil, bad[0]
	}
	return value, append(unused, s.Ignored...), nil
}

// without removes the key at a dotted path, whose parts may have dots. False:
// it is in a list.
func without(m map[string]any, path string) bool {
	if _, ok := m[path]; ok {
		delete(m, path)
		return true
	}
	for k, v := range m {
		if rest, ok := strings.CutPrefix(path, k+"."); ok {
			if in, ok := v.(map[string]any); ok && without(in, rest) {
				return true
			}
		}
	}
	return false
}

// ProjectSetting says where a value from a project's settings file can go:
// "" where it is from, "local" when no repository can set it and the person
// can for this project, "user" when only their own settings file can.
func ProjectSetting(key string, value json.RawMessage) string {
	data, err := json.Marshal(map[string]json.RawMessage{key: value})
	var s Settings
	if err != nil || decodeSettings(data, &s) != nil {
		return ""
	}
	where := ""
	for _, k := range droppedKeys(&s, s.narrowed()) {
		switch top, _, _ := strings.Cut(k, "."); {
		case userOnlyKeys[top]:
			return "user"
		case !slices.Contains([]string{"outputStyle", "agent", "worktree", "language", "attribution", "includeCoAuthoredBy"}, top): // these count once the folder is trusted (readKnownLayer)
			where = "local"
		}
	}
	return where
}

// ApplySettings writes the values into a settings file, all or none. Another
// value that is there is replaced only with replace.
func ApplySettings(path string, edits []SettingEdit, replace bool) error {
	names := ""
	if len(edits) > 0 && len(edits[0].Key) > 0 {
		names = edits[0].Key[0]
	}
	var bad error
	edited := func(raw map[string]any) {
		for _, e := range edits {
			var v any
			dec := json.NewDecoder(bytes.NewReader(e.Value))
			dec.UseNumber()
			if err := dec.Decode(&v); err != nil {
				bad = err
				return
			}
			have, there := lookupPath(raw, e.Key)
			switch {
			case there && e.Merge:
				v = merged(have, v)
			case there && !replace && string(encodeValue(have)) != string(encodeValue(v)):
				bad = errs.Errorf("%s: %w", e.Key[len(e.Key)-1], ErrOtherValue)
				return
			}
			setPath(raw, e.Key, v, false)
		}
	}
	// Looked at first, so that a refusal writes nothing.
	raw := map[string]any{}
	if data, err := ReadSettingsFile(path); err == nil {
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		_ = dec.Decode(&raw)
	}
	if edited(raw); bad != nil {
		return bad
	}
	return editSettingsAt(path, names, edited)
}

func encodeValue(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// merged adds to a list what it does not have, and to an object's lists
// likewise.
func merged(have, more any) any {
	switch m := more.(type) {
	case []any:
		h, ok := have.([]any)
		if !ok {
			return more
		}
		out := slices.Clone(h)
		for _, v := range m {
			b := encodeValue(v)
			if !slices.ContainsFunc(out, func(o any) bool { return bytes.Equal(encodeValue(o), b) }) {
				out = append(out, v)
			}
		}
		return out
	case map[string]any:
		h, ok := have.(map[string]any)
		if !ok {
			return more
		}
		for k, v := range m {
			if old, there := h[k]; there {
				h[k] = merged(old, v)
			} else {
				h[k] = v
			}
		}
		return h
	}
	return have
}

// NotOwn says why a settings.local.json is not the person's: the repository
// brought it along. "" for one that is.
func NotOwn(path string) string { return notOwn(path) }
