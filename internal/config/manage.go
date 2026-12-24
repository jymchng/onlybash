package config

// Helpers behind `onlybash config get|set|unset|check|add-provider`: the
// settings scopes Claude Code has (user, project, local), reading a value
// with the file it comes from, and checking every file at once.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
)

// ScopePath is the settings file of a scope: "user" (~/.onlybash/
// settings.json), "project" (./.onlybash/settings.json, shared with the
// repository) or "local" (./.onlybash/settings.local.json, this machine only).
func ScopePath(scope string) (string, error) {
	switch scope {
	case "", "user":
		return SettingsPath(), nil
	case "project", "local":
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		shared, local := projectSettingsPaths(wd)
		if scope == "project" {
			return shared, nil
		}
		return local, nil
	}
	return "", errs.Errorf("unknown scope %q (want user, project or local)", scope)
}

// SetSettingAt is SetSetting for the settings file at path.
//
//go:noinline
func SetSettingAt(path, key, value string) error { return setSettingAt(path, key, value) }

// SettingSource is one file's value for a key.
type SettingSource struct {
	Path  string
	Value any
	// Unused is set for a key a committed project file may not set.
	Unused bool
}

// GetSetting reads a dotted key from every settings file, lowest precedence
// first (built-in providers, user, project, local, managed). The last entry
// is the value in effect unless an environment variable overrides it.
func GetSetting(key string) ([]SettingSource, error) {
	parts := splitKey(key)
	if len(parts) == 0 || parts[0] == "" {
		return nil, errors.New("empty key")
	}
	var out []SettingSource
	var builtin map[string]any
	if json.Unmarshal(builtinProviders, &builtin) == nil {
		if v, ok := lookupPath(builtin, parts); ok {
			out = append(out, SettingSource{Path: "built-in", Value: v})
		}
	}
	dropped := DroppedSettings()
	for _, p := range SettingsPaths() {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal(data, &raw); err != nil {
			return out, errs.Errorf("settings %s: %w", p, err)
		}
		if v, ok := lookupPath(raw, parts); ok {
			unused := slices.ContainsFunc(dropped, func(d Dropped) bool { return d.Path == p && len(d.unknown) == 0 && d.covers(key) })
			out = append(out, SettingSource{Path: p, Value: v, Unused: unused})
		}
	}
	return out, nil
}

func lookupPath(m map[string]any, parts []string) (any, bool) {
	var cur any = m
	for _, p := range parts {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = mm[p]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// FileProblems is what CheckFiles found in one settings file.
type FileProblems struct {
	Path   string
	Errors []error
}

// CheckFiles decodes and checks every settings file that exists, returning
// the files read and their problems (unknown keys, invalid JSON, values
// Check rejects).
func CheckFiles() (read []string, problems []FileProblems) {
	for _, p := range SettingsPaths() {
		data, err := os.ReadFile(p)
		if _, lerr := os.Lstat(p); err != nil && lerr != nil && errors.Is(err, os.ErrNotExist) {
			continue
		}
		read = append(read, p)
		if err != nil {
			problems = append(problems, FileProblems{Path: p, Errors: []error{err}})
			continue
		}
		var s Settings
		if err := decodeSettings(data, &s); err != nil {
			problems = append(problems, FileProblems{Path: p, Errors: []error{err}})
			continue
		}
		if errs := s.Check(); len(errs) > 0 {
			problems = append(problems, FileProblems{Path: p, Errors: errs})
		}
	}
	return read, problems
}

// ExamplePath is where `onlybash config init` writes the annotated template
// when a settings file already exists.
func ExamplePath() string { return filepath.Join(Home(), "settings.example.json") }

// WriteExample writes the annotated template to ExamplePath (replacing an
// older copy), leaving settings.json alone.
func WriteExample() (string, error) {
	path := ExamplePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return path, err
	}
	return path, disk.Overwrite(path, initSettings, 0o600)
}

// ProviderEntry is a provider definition built from `config add-provider`
// flags, checked like any settings edit.
func ProviderEntry(api, baseURL, auth, keyEnv, keyHelper, modelID string, local bool) (map[string]any, error) {
	e := map[string]any{"api": api, "baseUrl": strings.TrimRight(baseURL, "/"), "discoverModels": true}
	if auth != "" {
		e["auth"] = auth
	}
	if keyEnv != "" {
		e["apiKeyEnv"] = []string{keyEnv}
	}
	if keyHelper != "" {
		e["apiKeyHelper"] = keyHelper
	}
	if modelID != "" {
		e["model"] = modelID
	}
	if local {
		e["local"] = true
	}
	data, _ := json.Marshal(map[string]any{"providers": map[string]any{"x": e}})
	var s Settings
	if err := decodeSettings(data, &s); err != nil {
		return nil, err
	}
	if errs := s.Check(); len(errs) > 0 {
		return nil, errors.New(strings.Replace(errs[0].Error(), "providers.x.", "", 1))
	}
	return e, nil
}
