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
	// MaxEffortLevel stands for the file's own maxEffortLevel.
	MaxEffortLevel string `json:"maxEffortLevel,omitempty"`
	// AutoCompactWindow is the window it is compacted in, tokens or "auto"
	// (compact_model.go).
	AutoCompactWindow any     `json:"autoCompactWindow,omitempty"`
	Comment           Comment `json:"$comment,omitempty"`
}

// EffortLevels are the reasoning effort levels, lowest first.
var EffortLevels = model.EffortLevels

// savedEfforts are the known levels a settings file may hold; max is for one
// session only.
var savedEfforts = EffortLevels[:4]

// savesEffort reports whether a settings file may hold level: one of
// savedEfforts, or a level of the provider's own.
func savesEffort(level string) bool {
	read, _ := model.ReadEffort(level)
	return read != "" && read == level && level != "max"
}

// EffortSettings is what the settings files say about reasoning effort. A
// value does not change; Save returns a new one.
type EffortSettings struct {
	layers    []effortLayer // lowest first
	providers *Settings
	arg       *Settings
	limits    []effortLayer // read again since (WithLimits), nil: those of layers
}

type effortLayer struct {
	path    string // "--settings" for the flag
	user    bool   // the person's own file for every project
	level   string
	max     string
	compact int // autoCompactTokens
	models  map[string]ModelSetting
}

// cap is the highest level the file lets a model have, "" for no limit.
func (l *effortLayer) cap(id string) string {
	most := l.max
	for _, k := range entriesOf(l.models, id) {
		if v := l.models[k].MaxEffortLevel; slices.Contains(EffortLevels, v) {
			most = v
			break
		}
	}
	if !slices.Contains(savedEfforts, most) { // max, or no level that has a rank
		return ""
	}
	return most
}

// Cap is the highest effort a model may run at, the lowest of what the files
// say, or "".
func (e *EffortSettings) Cap(id string) string {
	out := ""
	if e != nil {
		layers := e.layers
		if e.limits != nil {
			layers = e.limits
		}
		for i := range layers {
			out = lowerEffort(out, layers[i].cap(id))
		}
	}
	return out
}

// WithLimits is e with the limits that the files have now: a run reads them
// each time, while the levels hold from the start of a conversation.
func (e *EffortSettings) WithLimits() *EffortSettings {
	if e == nil {
		return nil
	}
	now, err := LoadEffort(e.arg)
	if err != nil {
		return e
	}
	next := *e
	next.limits = append([]effortLayer{}, now.layers...)
	return &next
}

// lowerEffort is the lower of two levels that have a rank; "" is no level.
func lowerEffort(a, b string) string {
	if a == "" || b != "" && slices.Index(EffortLevels, b) < slices.Index(EffortLevels, a) {
		return b
	}
	return a
}

// CappedEffort is the level to ask a model for when level is wanted and most
// is its Cap. A level that has no rank may be above it, so the Cap itself is
// asked for. Without a wanted level the provider's default counts, which can
// be above: high for a Claude, medium or nothing known for the others.
func CappedEffort(id, level, most string) string {
	if level != "" && most != "" && !model.KnownEffort(level) {
		return most
	}
	if level != "" {
		return lowerEffort(level, most)
	}
	if family, _ := model.ClaudeVersion(id); most == "low" || most == "medium" || most == "high" && family != "" {
		return most
	}
	return ""
}

// EffortCap gives the Cap of each model for a run in projectDir. sources are
// as for PermissionRules. A file that cannot be read stops the run elsewhere.
func EffortCap(projectDir string, sources []string, flag ...*Settings) func(id string) string {
	e := &EffortSettings{}
	add := func(source, path string) {
		if source != "" && len(sources) > 0 && !slices.Contains(sources, source) {
			return
		}
		if s, err := readLayerOr(path, flag, readKnownLayer); err == nil && s != nil {
			e.layers = append(e.layers, effortLayer{max: s.MaxEffortLevel, models: s.ModelSettings})
		}
	}
	add(SourceUser, SettingsPath())
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		add(SourceProject, shared)
		add(SourceLocal, local)
	}
	if flagLayer(flag) != nil {
		add("", FlagPath)
	}
	add("", ManagedSettingsPath())
	return e.Cap
}

// SavedEffort is a level found in the settings.
type SavedEffort struct {
	Level string
	Key   string // effortLevel or modelSettings
	Path  string // the file, or --settings
}

func (s *Settings) addEffort(path string, from *Settings) {
	if from.EffortLevel != "" || from.MaxEffortLevel != "" || from.AutoCompactTokens > 0 || len(from.ModelSettings) > 0 {
		s.efforts = append(s.efforts, effortLayer{path: path, user: path == SettingsPath() && !from.committed,
			level: from.EffortLevel, max: from.MaxEffortLevel, compact: from.AutoCompactTokens, models: from.ModelSettings})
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

// Taken is what the model runs at when level is asked for ("" for none), with
// its Cap; an unknown provider is taken to have every level.
func (e *EffortSettings) Taken(provider, id, level string) string {
	if e == nil {
		return level
	}
	if level = CappedEffort(id, level, e.Cap(id)); level == "" {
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

// TakesOwn reports whether a level that is none of EffortLevels can reach the
// model: it takes levels, no Cap is in force and reasoning.efforts, if set,
// has one.
func (e *EffortSettings) TakesOwn(provider, id string) bool {
	if e == nil {
		return true
	}
	if e.Cap(id) != "" || e.Taken(provider, id, "low") == "" {
		return false
	}
	_, p, ok := e.providers.LookupProvider(provider)
	return !ok || model.Wire(p.API) == model.WireAnthropic || p.Reasoning == nil || p.Reasoning.Efforts == nil ||
		slices.ContainsFunc(p.Reasoning.Efforts, func(l string) bool { return !model.KnownEffort(l) })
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
