package tui

// /skill-doctor: the Stats tab of the /plugin panel, as in Claude Code. The
// report itself is in internal/skills, which -p prints as text.

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/skills"
)

// showCosts fills the Stats tab from a fetch of the skills.
func (m *model) showCosts(uses *skills.Uses) {
	if s := m.pluginPanel; s != nil {
		s.costs = skills.Costs(m.allSkills(), uses)
		s.summary, s.from = skills.CostSummary(s.costs, uses), nil
		for i := range s.costs {
			s.from = append(s.from, skillOrigin(&s.costs[i].Skill, projectDir(&m.opts)))
		}
	}
}

func (s *pluginSheet) costRows(st *styles) (out []pluginRow) {
	for i := range s.costs {
		c := &s.costs[i]
		row := pluginRow{kind: "skill", id: c.Skill.Name, title: c.Skill.Name, about: s.from[i], mark: st.dim.Render(" · " + c.Price())}
		if used := c.Used(); c.Waste {
			row.mark += st.yellow.Render(" · " + used)
		} else if used != "" {
			row.mark += st.dim.Render(" · " + used)
		}
		out = append(out, row)
	}
	return out
}

// openCostlySkill goes where the skill can be turned off: the page of its
// plugin, or /skills.
func (m *model) openCostlySkill(s *pluginSheet, name string) tea.Cmd {
	k, _ := skills.Find(m.allSkills(), name)
	for i := range s.list {
		if p := &s.list[i]; k.Plugin != "" && p.Enabled && strings.HasPrefix(p.ID, k.Plugin+"@") {
			s.goTab(tabInstalled)
			s.page = p.ID
			return nil
		}
	}
	m.pluginPanel, m.skillsAt = nil, name
	return m.runCommand("/skills", "")
}
