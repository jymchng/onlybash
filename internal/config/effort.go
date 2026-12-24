package config

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/model"
)

// ModelSetting is one model's entry in settings modelSettings.
type ModelSetting struct {
	// EffortLevel is the reasoning effort saved for the model (/effort).
	EffortLevel string `json:"effortLevel,omitempty"`
	// Claude Code's other fields: accepted, not used.
	MaxEffortLevel    string  `json:"maxEffortLevel,omitempty"`
	AutoCompactWindow any     `json:"autoCompactWindow,omitempty"`
	Comment           Comment `json:"$comment,omitempty"`
}

// EffortLevels are the reasoning effort levels, lowest first.
var EffortLevels = model.EffortLevels

// savedEfforts are the levels a settings file may hold; max is for one
// session only.
var savedEfforts = EffortLevels[:4]

func savesEffort(level string) bool { return slices.Contains(savedEfforts, level) }

// EffortSettings is what the settings files say about reasoning effort. A
// value does not change; Save returns a new one.
type EffortSettings struct {
	layers    []effortLayer // lowest first
	providers *Settings
	arg       *Settings
}

type effortLayer struct {
	path   string // "--settings" for the flag
	user   bool   // the person's own file for every project
	level  string
	models map[string]ModelSetting
}

// SavedEffort is a level found in the settings.
type SavedEffort struct {
	Level string
	Key   string // effortLevel or modelSettings
	Path  string // the file, or --settings
}

func (s *Settings) addEffort(path string, from *Settings) {
	if from.EffortLevel != "" || len(from.ModelSettings) > 0 {
		s.efforts = append(s.efforts, effortLayer{path: path, user: path == SettingsPath() && !from.committed,
			level: from.EffortLevel, models: from.ModelSettings})
	}
}

// LoadEffort reads the settings files; arg is the --settings flag's, which
// only managed settings outrank, or nil.
func LoadEffort(arg *Settings) (*EffortSettings, error) {
	st, err := LoadSettings()
	if err != nil {
		return nil, err
	}
	if arg != nil {
		n := len(st.efforts)
		st.addEffort("--settings", arg)
		if len(st.efforts) > n && n > 0 && st.efforts[n-1].path == ManagedSettingsPath() {
			st.efforts[n-1], st.efforts[n] = st.efforts[n], st.efforts[n-1]
		}
	}
	return &EffortSettings{layers: st.efforts, providers: st, arg: arg}, nil
}

// For is the level the settings give a model: from the highest file that has
// one for it, and in one file its own entry before effortLevel.
func (e *EffortSettings) For(id string) SavedEffort {
	if e == nil {
		return SavedEffort{}
	}
	for _, l := range slices.Backward(e.layers) {
		for _, k := range entriesOf(l.models, id) {
			if v := l.models[k].EffortLevel; savesEffort(v) {
				return SavedEffort{v, "modelSettings", l.path}
			}
		}
		if savesEffort(l.level) && !(l.user && ownEffortOnly(id)) {
			return SavedEffort{l.level, "effortLevel", l.path}
		}
	}
	return SavedEffort{}
}

// Without is the settings as they are once Save has removed the model's level.
func (e *EffortSettings) Without(id string) *EffortSettings {
	if e == nil {
		return nil
	}
	next := *e
	next.layers = slices.Clone(e.layers)
	for i, l := range next.layers {
		if l.path != SettingsPath() {
			continue
		}
		next.layers[i].models = maps.Clone(l.models)
		for _, k := range entriesOf(l.models, id) {
			delete(next.layers[i].models, k)
		}
	}
	return &next
}

// Passed is the user file's effortLevel when it does not count for the model.
func (e *EffortSettings) Passed(id string) string {
	if e != nil && ownEffortOnly(id) {
		for _, l := range e.layers {
			if l.user && savesEffort(l.level) {
				return l.level
			}
		}
	}
	return ""
}

// ownEffortOnly reports whether the user file's effortLevel is not for this
// model, as in Claude Code: it was often saved for an older model, and these
// have a default of their own.
func ownEffortOnly(id string) bool {
	family, v := model.ClaudeVersion(id)
	return family == "fable" && v >= 502 || family != "" && family != "fable" && v >= 505
}

// entriesOf are the keys of models that name the model id, its exact name
// first.
func entriesOf[V any](models map[string]V, id string) []string {
	var out []string
	want := model.CanonicalName(id)
	for _, k := range slices.Sorted(maps.Keys(models)) {
		switch {
		case k == id:
			out = append([]string{k}, out...)
		case strings.EqualFold(model.CanonicalName(k), want):
			out = append(out, k)
		}
	}
	return out
}

// Taken is what the model runs at when level is asked for ("" for none); an
// unknown provider is taken to have every level.
func (e *EffortSettings) Taken(provider, id, level string) string {
	if e == nil || level == "" {
		return level
	}
	_, p, ok := e.providers.LookupProvider(provider)
	if !ok {
		return level
	}
	var efforts []string
	if p.Reasoning != nil {
		efforts = p.Reasoning.Efforts
	}
	return model.TakenEffort(model.Wire(p.API), efforts, id, level)
}

// ThinkingStops reports whether requests can turn the model's thinking off.
func (e *EffortSettings) ThinkingStops(provider, id string) bool {
	if e == nil {
		return false
	}
	_, p, ok := e.providers.LookupProvider(provider)
	return ok && (p.Reasoning != nil && len(p.Reasoning.Off) > 0 && model.Wire(p.API) == model.WireOpenAI ||
		model.Wire(p.API) == model.WireAnthropic && model.ClaudeThinkingStops(id))
}

// Save keeps level for the model in the user settings, or with "" removes the
// level kept there, and returns the settings after it.
func (e *EffortSettings) Save(id, level string) (*EffortSettings, error) {
	if model.CanonicalName(id) == "" {
		return e, errors.New("the model in use is not known")
	}
	if err := saveEffortAt(SettingsPath(), id, level); err != nil {
		return e, err
	}
	var arg *Settings
	if e != nil {
		arg = e.arg
	}
	next, err := LoadEffort(arg)
	if err != nil {
		return e, err
	}
	return next, nil
}

func saveEffortAt(path, id, level string) error {
	if level == "" {
		if st, err := readKnown(path); err == nil && !slices.ContainsFunc(entriesOf(st.ModelSettings, id), func(k string) bool {
			return st.ModelSettings[k].EffortLevel != ""
		}) {
			return nil // nothing to remove: leave the file alone
		}
	}
	return editSettingsAt(path, "modelSettings", func(raw map[string]any) {
		all, _ := raw["modelSettings"].(map[string]any)
		if all == nil {
			all = map[string]any{}
		}
		name := model.CanonicalName(id)
		for i, k := range entriesOf(all, id) {
			entry, ok := all[k].(map[string]any)
			if !ok {
				continue // not an object: the check of the result says so
			}
			if delete(entry, "effortLevel"); i == 0 {
				name = k
			} else if len(entry) == 0 {
				delete(all, k)
			}
		}
		entry, _ := all[name].(map[string]any)
		if level != "" {
			if entry == nil {
				entry = map[string]any{}
			}
			entry["effortLevel"] = level
			all[name] = entry
		} else if len(entry) == 0 {
			delete(all, name)
		}
		if raw["modelSettings"] = all; len(all) == 0 {
			delete(raw, "modelSettings")
		}
	})
}
