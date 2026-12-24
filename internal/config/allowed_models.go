package config

import "strings"

// spelled is a model id as it is compared: a provider's own spelling of a
// Claude model ("us.anthropic.claude-opus-5-5-v1:0", "anthropic/claude-opus-5.5")
// becomes the plain one. family is a Claude model's, "" for others.
func spelled(id string) (plain, family string) {
	id = strings.ToLower(id)
	if i := strings.Index(id, "claude-"); i >= 0 {
		id = strings.NewReplacer(".", "-", "@", "-", ":", "-").Replace(id[i:])
	}
	for _, f := range []string{"opus", "sonnet", "haiku", "fable"} {
		if id == f || strings.HasPrefix(id, "claude-") && strings.Contains(id+"-", "-"+f+"-") {
			return id, f
		}
	}
	return id, ""
}

// modelIn finds a model in availableModels or deniedModels. An entry is the id, a
// prefix ending in "*", and for Claude models a family ("opus") or a version,
// which covers what extends it, as in Claude Code. In the allowed ones an
// entry for one version of a family takes the place of the family's own.
func modelIn(list []string, id string, denied bool) bool {
	m, of := spelled(id)
	found, byFamily, narrower := false, false, false
	for _, entry := range list {
		e, family := spelled(entry)
		prefix, glob := strings.CutSuffix(entry, "*")
		first, alone := strings.CutSuffix(e, "-0")
		switch {
		case entry == id || glob && strings.HasPrefix(id, prefix):
			found = true
		case e != "" && e == family:
			byFamily = byFamily || of == e
			continue
		case family != "" && alone: // claude-opus-5-0 is Opus 5 alone; a date may follow
			found = found || m == first || strings.HasPrefix(m, first+"-") && len(m) > len(first)+8
		case e == m || (denied || family != "") && strings.HasPrefix(m, e+"-"):
			found = true
		}
		narrower = narrower || family != "" && family == of
	}
	return found || byFamily && (denied || !narrower)
}

// AllowedModels are the models that allow (settings availableModels) lets
// through; empty allows all.
func AllowedModels(allow, models []string) []string {
	return (&Settings{AvailableModels: allow}).AllowedModels(models)
}

// AllowedModels are the models that s lets through: availableModels without
// the managed deniedModels.
func (s *Settings) AllowedModels(models []string) []string {
	out := []string{}
	for _, m := range models {
		if (len(s.AvailableModels) == 0 || modelIn(s.AvailableModels, m, false)) && !modelIn(s.DeniedModels, m, true) {
			out = append(out, m)
		}
	}
	return out
}

// ModelSettings are the settings with availableModels as it holds for a run in
// projectDir: a project's files can only take models away, and change nothing
// when the managed settings have the list.
func ModelSettings(projectDir string, flag ...*Settings) (*Settings, error) {
	st, err := LoadSettings(flag...)
	if err != nil || projectDir == "" {
		return st, err
	}
	managed, err := readKnown(ManagedSettingsPath())
	if err != nil || len(managed.AvailableModels) > 0 {
		return st, err
	}
	shared, local := projectSettingsPaths(projectDir)
	for _, p := range []string{shared, local} {
		own, err := readKnown(p)
		if err != nil {
			return nil, err
		}
		if own.narrowTo(st); len(own.AvailableModels) > 0 {
			st.AvailableModels = own.AvailableModels
		}
	}
	return st, nil
}
