package server

import (
	"log/slog"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/skills"
)

// skillUses are the counts for /skill-doctor. Only the per-user daemon counts.
func (x *extensions) skillUses() *skills.Uses {
	if x == nil || !x.localProjects {
		return nil
	}
	return config.SkillUses()
}

// countSkills adds the counting to what a run calls for each skill it uses.
func (x *extensions) countSkills(use func(string)) func(string) {
	if x == nil || !x.localProjects {
		return use
	}
	return func(name string) {
		if err := config.CountSkill(name); err != nil {
			slog.Debug("a skill's use is not counted", "err", err)
		}
		if use != nil {
			use(name)
		}
	}
}
