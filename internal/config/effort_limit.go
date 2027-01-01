package config

import (
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// lowerLimits makes the limits lower case: LOW is low.
func (s *Settings) lowerLimits() {
	s.MaxEffortLevel = strings.ToLower(s.MaxEffortLevel)
	for name, m := range s.ModelSettings {
		m.MaxEffortLevel = strings.ToLower(m.MaxEffortLevel)
		s.ModelSettings[name] = m
	}
}

// wrongLimit is the error of a limit in the managed settings that is no
// level: nobody can say what the administrator meant, so nothing runs. In
// other files misread names it.
func (s *Settings) wrongLimit(path string) error {
	if path != ManagedSettingsPath() {
		return nil
	}
	wrong := func(key, v string) error {
		if v == "" || slices.Contains(EffortLevels, v) {
			return nil
		}
		return errs.Errorf("%s: %q is not one of %s", key, v, strings.Join(EffortLevels, ", "))
	}
	if err := wrong("maxEffortLevel", s.MaxEffortLevel); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(s.ModelSettings)) {
		if err := wrong("modelSettings."+name+".maxEffortLevel", s.ModelSettings[name].MaxEffortLevel); err != nil {
			return err
		}
	}
	return nil
}

// LimitEffort puts the limit most on a request: on the level it asks for, and
// on the default of a request without one where that can be above.
func LimitEffort(req *model.Request, most string) {
	req.EffortCap = most
	if req.Effort != "" || most == "low" || most == "medium" {
		req.Effort = CappedEffort(req.Model, req.Effort, most)
	}
}
