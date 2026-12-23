package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/editdist"
)

// unknownKey is a key of a settings file that this version does not know:
// a typo, or a setting of a newer OnlyBash.
type unknownKey struct {
	path string // dotted
	near string // the known key it resembles, if any
}

func (k unknownKey) String() string {
	if k.near == "" {
		return plain(k.path)
	}
	return fmt.Sprintf("%s (did you mean %q?)", plain(k.path), k.near)
}

var unmarshaler = reflect.TypeFor[json.Unmarshaler]()

// unknownKeys lists the keys in data that decoding it into a t skips, which
// are those json.Decoder.DisallowUnknownFields stops at, sorted.
func unknownKeys(data []byte, t reflect.Type, prefix string) []unknownKey {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if reflect.PointerTo(t).Implements(unmarshaler) {
		return nil
	}
	var out []unknownKey
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		var list []json.RawMessage
		_ = json.Unmarshal(data, &list) // the caller decoded data before
		for i, v := range list {
			out = append(out, unknownKeys(v, t.Elem(), fmt.Sprintf("%s%d.", prefix, i))...)
		}
		return out
	case reflect.Struct, reflect.Map:
	default:
		return nil
	}
	var obj map[string]json.RawMessage
	_ = json.Unmarshal(data, &obj)
	if t.Kind() == reflect.Map {
		for k, v := range obj {
			out = append(out, unknownKeys(v, t.Elem(), prefix+k+".")...)
		}
	} else {
		var known []string
		fields := map[string]reflect.Type{} // by lower-case name, as encoding/json matches
		for _, f := range reflect.VisibleFields(t) {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if !f.IsExported() || f.Anonymous || name == "-" {
				continue
			}
			if name == "" {
				name = f.Name
			}
			known = append(known, name)
			fields[strings.ToLower(name)] = f.Type
		}
		for k, v := range obj {
			if ft, ok := fields[strings.ToLower(k)]; ok {
				out = append(out, unknownKeys(v, ft, prefix+k+".")...)
			} else {
				out = append(out, unknownKey{path: prefix + k, near: nearest(k, known)})
			}
		}
	}
	slices.SortFunc(out, func(a, b unknownKey) int { return strings.Compare(a.path, b.path) })
	return out
}

// nearest is the one known name that key is probably a typo of, or "".
func nearest(key string, known []string) string {
	best, at := "", 3
	for _, name := range known {
		switch d := editdist.Distance(strings.ToLower(key), strings.ToLower(name)); {
		case d < at && 2*d < len(name):
			best, at = name, d
		case d == at:
			best = "" // two as near: no guess
		}
	}
	return best
}

func unknownList(keys []unknownKey, most int) string {
	var out []string
	for i, k := range keys {
		if i == most {
			out = append(out, fmt.Sprintf("and %d more", len(keys)-most))
			break
		}
		out = append(out, k.String())
	}
	return strings.Join(out, ", ")
}

func unknownKeysError(keys []unknownKey) error {
	switch len(keys) {
	case 0:
		return nil
	case 1:
		return errors.New("unknown field " + unknownList(keys, 1))
	}
	return errors.New("unknown fields " + unknownList(keys, 50))
}

func (s *Settings) unknownError(path string) error {
	if err := unknownKeysError(s.unknown); err != nil {
		return fmt.Errorf("settings %s: %w", path, err)
	}
	return nil
}

func droppedUnknown(path string, keys []unknownKey) Dropped {
	d := Dropped{Path: path, unknown: keys}
	for _, k := range keys {
		d.Keys = append(d.Keys, k.path)
	}
	return d
}

// UnknownSettings lists the unknown keys of the settings files that apply in
// projectDir. They do not stop a turn, so a person who looks at the rules is
// told.
func UnknownSettings(projectDir string) []Dropped {
	paths := []string{SettingsPath()}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		paths = append(paths, shared, local)
	}
	var out []Dropped
	for _, p := range slices.Compact(append(paths, ManagedSettingsPath())) {
		if s, err := readKnown(p); err == nil && len(s.unknown) > 0 {
			out = append(out, droppedUnknown(p, s.unknown))
		}
	}
	return out
}
