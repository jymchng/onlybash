package config

import "path/filepath"

// defaultWakeLimit is how many turns in a row the daemon starts for
// background work without a prompt from a person (PRD-065).
const defaultWakeLimit = 10

func (s *Settings) wake() (on bool, limit int) {
	on, limit = s.BackgroundWake == nil || *s.BackgroundWake, defaultWakeLimit
	if s.BackgroundWakeLimit != nil {
		limit = max(0, *s.BackgroundWakeLimit)
	}
	return on && limit > 0, limit
}

// lowerWakeOnly drops the wake settings of s, a project's file, that would
// allow more than base does.
func (s *Settings) lowerWakeOnly(base *Settings) {
	if s.BackgroundWake != nil && *s.BackgroundWake {
		s.BackgroundWake = nil
	}
	if s.BackgroundWakeLimit != nil {
		if _, limit := base.wake(); *s.BackgroundWakeLimit > limit {
			s.BackgroundWakeLimit = nil
		}
	}
}

// BackgroundWake reports whether the daemon may start turns for background
// work in a session of projectDir ("" for none), and how many in a row.
// Settings that cannot be read allow none: nobody is there to notice.
func BackgroundWake(projectDir string, flag ...*Settings) (on bool, limit int) {
	st, err := LoadSettings(flag...)
	if err != nil {
		return false, 0
	}
	if filepath.IsAbs(projectDir) {
		shared, local := projectSettingsPaths(projectDir)
		for _, p := range []string{shared, local} {
			if samePath(p, SettingsPath()) {
				continue
			}
			s, err := readKnown(p)
			if err != nil {
				return false, 0
			}
			s.lowerWakeOnly(st)
			if s.BackgroundWake != nil {
				st.BackgroundWake = s.BackgroundWake
			}
			if s.BackgroundWakeLimit != nil {
				st.BackgroundWakeLimit = s.BackgroundWakeLimit
			}
		}
	}
	return st.wake()
}
