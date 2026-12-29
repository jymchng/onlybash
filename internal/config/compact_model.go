package config

// The window of one model: modelSettings.MODEL.autoCompactWindow, which
// /autocompact saves, as Claude Code's does.

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/model"
)

// window reads AutoCompactWindow: a number of tokens or "auto", 0 for neither.
func (m *ModelSetting) window() int {
	switch v := m.AutoCompactWindow.(type) {
	case float64:
		if v >= 1 && v <= 1<<31-1 {
			return int(v)
		}
	case json.Number:
		n, _ := strconv.Atoi(v.String())
		return max(0, n)
	case string:
		if v == "auto" {
			return DefaultAutoCompactTokens
		}
	}
	return 0
}

// AutoCompactWindow is AutoCompactThreshold for a model. The highest file that
// has a window for it, or one for all models, decides; in one file the model's
// own goes first. The environment wins over both.
func AutoCompactWindow(id string, flag ...*Settings) int {
	n := AutoCompactThreshold(flag...)
	pct, share := envvar.Int("ONLYBASH_AUTOCOMPACT_PCT_OVERRIDE")
	if n == 0 || id == "" || share && pct > 0 && pct <= 100 || envvar.Set("ONLYBASH_AUTO_COMPACT_WINDOW") || strings.TrimSpace(os.Getenv("ONLYBASH_AUTOCOMPACT_TOKENS")) != "" {
		return n
	}
	if e, err := LoadEffort(flagLayer(flag)); err == nil {
		if w := e.window(id); w > 0 {
			return w
		}
	}
	return n
}

func (e *EffortSettings) window(id string) int {
	for i := len(e.layers) - 1; i >= 0; i-- {
		l := &e.layers[i]
		for _, k := range entriesOf(l.models, id) {
			if m := l.models[k]; m.window() > 0 {
				return m.window()
			}
		}
		if l.compact > 0 {
			return l.compact
		}
	}
	return 0
}

// SaveAutoCompactWindow keeps the window for the model in the user settings, 0
// for auto. Without a model that is known it is the one for all.
func SaveAutoCompactWindow(id string, tokens int) error {
	if model.CanonicalName(id) == "" {
		value := ""
		if tokens > 0 {
			value = strconv.Itoa(tokens)
		}
		return SetSetting("autoCompactTokens", value)
	}
	return editSettingsAt(SettingsPath(), "modelSettings", func(raw map[string]any) {
		all, _ := raw["modelSettings"].(map[string]any)
		if all == nil {
			all = map[string]any{}
		}
		name := model.CanonicalName(id)
		for i, k := range entriesOf(all, id) {
			if entry, ok := all[k].(map[string]any); ok {
				if delete(entry, "autoCompactWindow"); i == 0 {
					name = k
				} else if len(entry) == 0 {
					delete(all, k)
				}
			}
		}
		entry, _ := all[name].(map[string]any)
		if entry == nil {
			entry = map[string]any{}
		}
		if entry["autoCompactWindow"] = "auto"; tokens > 0 {
			entry["autoCompactWindow"] = tokens
		}
		all[name] = entry
		raw["modelSettings"] = all
	})
}
