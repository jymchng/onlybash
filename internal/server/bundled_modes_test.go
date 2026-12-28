package server

import (
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/skills"
)

// Card #487: what /skills switches off stays in its list, to be switched on
// again, and does not run; the model is told of none of them.
func TestBundledSkillsSwitchedOffAreListed(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	x, dir := &extensions{localProjects: true}, t.TempDir()
	list := func(flag *config.Settings) map[string]skills.Skill {
		found, problems := x.skills(dir, flag, nil)
		if len(problems) != 0 {
			t.Fatal(problems)
		}
		out := map[string]skills.Skill{}
		for _, s := range found {
			if s.ListedToModel() {
				t.Errorf("the model is told of %s", s.Name)
			}
			out[s.Name] = s
		}
		return out
	}
	for _, name := range []string{"deep-research", skills.Simplify} {
		for _, mode := range []string{skills.ModeOff, skills.ModeUserOnly, skills.ModeNameOnly} {
			s, ok := list(&config.Settings{SkillOverrides: map[string]string{name: mode}})[name]
			if !ok || s.Mode != mode || s.Scope != skills.ScopeBundled {
				t.Errorf("%s %s: %v %+v", name, mode, ok, s)
			}
		}
	}
	if got := list(&config.Settings{DisableBundledSkills: true, SkillOverrides: map[string]string{"deep-research": skills.ModeOff}}); len(got) != 0 {
		t.Errorf("disableBundledSkills: %v", got)
	}
}
