package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// HookSettings is what one settings file says about hooks, as written
// (PRD-058). internal/hooks parses it.
type HookSettings struct {
	Hooks                 json.RawMessage
	DisableAllHooks       json.RawMessage
	AllowManagedHooksOnly json.RawMessage
	EnableHooks           json.RawMessage
}

// ReadHookSettings reads the hook settings of the file at path. It does not
// check the rest of the file, so a mistake elsewhere does not silently drop
// a person's guard. A missing file has none.
func ReadHookSettings(path string) (HookSettings, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return HookSettings{}, nil
	}
	if err != nil {
		return HookSettings{}, fmt.Errorf("settings: %w", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return HookSettings{}, fmt.Errorf("settings %s: %w", path, err)
	}
	h, err := takeHookSettings(raw)
	if err != nil {
		return HookSettings{}, fmt.Errorf("settings %s: %w", path, err)
	}
	return h, nil
}

// takeHookSettings removes the hook keys from a settings document. Another
// spelling ("Hooks") is an unknown key, though encoding/json would take it
// for the field.
func takeHookSettings(raw map[string]json.RawMessage) (HookSettings, error) {
	var h HookSettings
	for key, dst := range map[string]*json.RawMessage{
		"hooks": &h.Hooks, "disableAllHooks": &h.DisableAllHooks,
		"allowManagedHooksOnly": &h.AllowManagedHooksOnly, "enableHooks": &h.EnableHooks,
	} {
		*dst = raw[key]
		delete(raw, key)
		for k := range raw {
			if strings.EqualFold(k, key) {
				return HookSettings{}, fmt.Errorf("json: unknown field %q", k)
			}
		}
	}
	return h, nil
}
