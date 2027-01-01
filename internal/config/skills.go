package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"sort"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/skills"
)

// knownOverride reports whether a file may set an override to mode. Empty is
// none: it would turn on what another file turns off.
func knownOverride(mode string) bool { return mode == "on" || skills.ValidMode(mode) }

// SkillOverrides returns the skillOverrides in effect for projectDir ("" =
// user settings only), lowest precedence first: Claude Code's
// <project>/.claude/settings.json and settings.local.json (so its /skills
// choices carry over), then OnlyBash's user, project and project-local
// settings, then the managed file.
func SkillOverrides(projectDir string, flag ...*Settings) (map[string]string, error) {
	out := map[string]string{}
	add := func(m map[string]string) {
		for k, v := range m {
			if knownOverride(v) { // else a typo would turn on what another file turns off
				out[k] = v
			}
		}
	}
	if projectDir != "" {
		for _, f := range []string{"settings.json", "settings.local.json"} {
			add(claudeSkillOverrides(filepath.Join(projectDir, ".claude", f)))
		}
	}
	paths := []string{SettingsPath()}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		paths = append(paths, shared, local)
	}
	paths = append(paths, ManagedSettingsPath())
	for _, p := range withFlag(paths, flag) {
		s, err := readLayerOr(p, flag, readKnownLayer)
		if err != nil {
			return nil, err
		}
		s.SkillOverrides = byNormalName(s.SkillOverrides)
		if s.committed {
			s.narrowTo(&Settings{SkillOverrides: out})
		}
		add(s.SkillOverrides)
	}
	return out, nil
}

// claudeSkillOverrides reads skillOverrides from a Claude Code settings file,
// ignoring every other key (and any error: it is not our file).
func claudeSkillOverrides(path string) map[string]string {
	data, err := disk.ReadRegular(path, maxSettingsFile)
	if err != nil {
		return nil
	}
	var f struct {
		SkillOverrides map[string]string `json:"skillOverrides"`
	}
	// An entry that is no text is empty, and the others count.
	if err := json.Unmarshal(data, &f); err != nil && !errors.As(err, new(*json.UnmarshalTypeError)) {
		return nil
	}
	return byNormalName(f.SkillOverrides)
}

// byNormalName are the entries under the names that the skills have.
func byNormalName(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		if n := skills.NormalName(k); n == k || m[n] == "" {
			out[n] = v
		}
	}
	return out
}

// SetSkillOverrides records /skills changes (name → mode, "" = on) in the
// project's .onlybash/settings.local.json, or the user settings when there
// is no project. An "on" entry is written as "on" only when a lower file
// still overrides the skill; otherwise the key is removed.
func SetSkillOverrides(projectDir string, changes map[string]string) error {
	path := SettingsPath()
	if projectDir != "" {
		_, path = projectSettingsPaths(projectDir)
	}
	cur, err := readSettings(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	next := map[string]string{}
	for k, v := range cur.SkillOverrides {
		next[k] = v
	}
	names := make([]string, 0, len(changes))
	for n := range changes {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		delete(next, n)
		if m := changes[n]; skills.ValidMode(m) {
			next[n] = m
		}
	}
	write := func() error {
		value := ""
		if len(next) > 0 {
			b, err := json.Marshal(next)
			if err != nil {
				return err
			}
			value = string(b)
		}
		return setSettingAt(path, "skillOverrides", value)
	}
	if err := write(); err != nil {
		return err
	}
	// A skill switched back on must also beat another file's override.
	still, err := SkillOverrides(projectDir)
	if err != nil {
		return err
	}
	again := false
	for _, n := range names {
		if changes[n] == "" && still[n] != "" && still[n] != "on" {
			next[n] = "on"
			again = true
		}
	}
	if again {
		return write()
	}
	return nil
}
