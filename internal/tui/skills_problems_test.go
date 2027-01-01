package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/skills"
)

// Many problems of skills do not push the top of /skills or its keys off the
// screen (card #541).
func TestSkillProblemsLeaveThePanelWhole(t *testing.T) {
	var problems []string
	for i := range 12 {
		problems = append(problems, fmt.Sprintf("/home/me/.claude/skills/number-%d: no SKILL.md in this folder, so it is no skill. Write one, or remove the folder", i))
	}
	for _, width := range []int{60, 100} {
		for _, height := range []int{24, 30, 90} {
			m := newModel(plainOpts())
			m.width, m.height = width, height
			m.openSkillsSheet([]skills.Skill{{Name: "a", ModelInvocable: true}}, problems)
			s := stripANSI(m.renderSkillsSheet(width))
			if n := strings.Count(s, "\n"); n > height-2 && height < 90 {
				t.Errorf("%dx%d: %d lines:\n%s", width, height, n, s)
			}
			if shown := strings.Count(s, "⚠"); shown == 0 || (shown == 12) == strings.Contains(s, "more: onlybash skills") || height == 90 && shown != 12 {
				t.Errorf("%dx%d: %d shown:\n%s", width, height, shown, s)
			}
		}
	}
}
