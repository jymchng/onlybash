package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/editdist"
	"github.com/jymchng/onlybash/internal/errs"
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
		keys := keysOf(t)
		for k, v := range obj {
			if ft, ok := keys.types[strings.ToLower(k)]; ok {
				out = append(out, unknownKeys(v, ft, prefix+k+".")...)
			} else {
				out = append(out, unknownKey{path: prefix + k, near: nearest(k, keys.names)})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })
	return out
}

// structKeys are the JSON keys of a struct type.
type structKeys struct {
	names []string
	types map[string]reflect.Type // by lower-case name, as encoding/json matches
}

// structKeysOf holds them by type: a turn reads the settings many times, and
// listing the fields costs more than the rest of reading a small file.
var structKeysOf sync.Map

func keysOf(t reflect.Type) structKeys {
	if k, ok := structKeysOf.Load(t); ok {
		return k.(structKeys)
	}
	keys := structKeys{types: map[string]reflect.Type{}}
	for _, f := range reflect.VisibleFields(t) {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if !f.IsExported() || f.Anonymous || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		keys.names = append(keys.names, name)
		keys.types[strings.ToLower(name)] = f.Type
	}
	structKeysOf.Store(t, keys)
	return keys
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

func unknownList(keys []unknownKey, most int, say func(string) string) string {
	var out []string
	for i, k := range keys {
		if i == most {
			out = append(out, fmt.Sprintf(say("and %d more"), len(keys)-most))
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
		return errors.New("unknown field " + unknownList(keys, 1, asIs))
	}
	return errors.New("unknown fields " + unknownList(keys, 50, asIs))
}

func (s *Settings) unknownError(path string) error {
	err := unknownKeysError(s.unknown)
	if err == nil {
		return nil
	}
	if slices.ContainsFunc(s.unknown, func(k unknownKey) bool { return k.near == "" }) {
		// Somebody who went back one version, more often than a typo.
		return errs.Errorf("settings %s: %w. If a newer version wrote it there, `onlybash update` installs one that knows it; else take it out of the file", path, err)
	}
	return errs.Errorf("settings %s: %w", path, err)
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
