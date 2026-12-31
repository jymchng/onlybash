package config

import (
	"encoding/json"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// HookSettings is what one settings file says about hooks, as written
// (PRD-058). internal/hooks parses it.
type HookSettings struct {
	Hooks                 json.RawMessage
	DisableAllHooks       json.RawMessage
	AllowManagedHooksOnly json.RawMessage
	EnableHooks           json.RawMessage
	// These two limit http hooks.
	AllowedHTTPHookURLs    json.RawMessage
	HTTPHookAllowedEnvVars json.RawMessage
}

// ReadHookSettings reads the hook settings of the file at path. It does not
// check the rest of the file, so a mistake elsewhere does not silently drop
// a person's guard. A missing file has none.
func ReadHookSettings(path string) (HookSettings, error) {
	var h HookSettings
	err := readSettled(path, settleTries, func(data []byte) (err error) {
		data, _ = readable(path, data)
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		h, err = takeHookSettings(raw)
		return err
	})
	return h, err
}

// takeMisspelledHooks removes keys that differ from a hook key only in case,
// and lists them as unknown.
func takeMisspelledHooks(raw map[string]json.RawMessage) []unknownKey {
	var out []unknownKey
	for _, key := range []string{"hooks", "disableAllHooks", "allowManagedHooksOnly", "enableHooks", "allowedHttpHookUrls", "httpHookAllowedEnvVars"} {
		for k := range raw {
			if k != key && strings.EqualFold(k, key) {
				out = append(out, unknownKey{path: k, near: key})
				delete(raw, k)
			}
		}
	}
	return out
}

// takeHookSettings removes the hook keys from a settings document. Another
// spelling ("Hooks") is an unknown key, though encoding/json would take it
// for the field.
func takeHookSettings(raw map[string]json.RawMessage) (HookSettings, error) {
	var h HookSettings
	for key, dst := range map[string]*json.RawMessage{
		"hooks": &h.Hooks, "disableAllHooks": &h.DisableAllHooks,
		"allowManagedHooksOnly": &h.AllowManagedHooksOnly, "enableHooks": &h.EnableHooks,
		"allowedHttpHookUrls": &h.AllowedHTTPHookURLs, "httpHookAllowedEnvVars": &h.HTTPHookAllowedEnvVars,
	} {
		*dst = raw[key]
		delete(raw, key)
		for k := range raw {
			if strings.EqualFold(k, key) {
				return HookSettings{}, errs.Errorf("json: unknown field %q", k)
			}
		}
	}
	return h, nil
}
