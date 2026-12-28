package skills

import (
	"cmp"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Uses is how often each skill ran on this computer, by its name, since the
// counting began. Nothing else about a use is kept.
type Uses struct {
	Since time.Time      `json:"since,omitzero"`
	Count map[string]int `json:"count,omitempty"`
}

// Cost is one skill in the report of /skill-doctor.
type Cost struct {
	Skill  Skill
	Tokens int  // of its line in every request, 0 when it has none
	Uses   int  // -1: not known
	Waste  bool // it has a line, and never ran
}

// Costs are the person's own skills, those that cost something and never ran
// first, and of these the dearest. As in Claude Code the bundled ones and the
// administrator's are not in it. uses is nil where nobody counts.
func Costs(list []Skill, uses *Uses) []Cost {
	out := []Cost{}
	for i := range list {
		s := &list[i]
		if s.Scope == ScopeBundled || s.Scope == ScopeManaged || s.Workflow {
			continue
		}
		c := Cost{Skill: *s, Uses: -1}
		if s.ListedToModel() && s.Paths == "" && s.Folder == "" {
			c.Tokens = (len(s.ListingLine()) + 3) / 4
		}
		if uses != nil {
			c.Uses = uses.Count[s.Name]
		}
		c.Waste = c.Tokens > 0 && c.Uses == 0
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := &out[i], &out[j]
		if a.Waste != b.Waste {
			return a.Waste
		}
		return cmp.Or(b.Tokens-a.Tokens, a.Uses-b.Uses, strings.Compare(a.Skill.Name, b.Skill.Name)) < 0
	})
	return out
}

// Price says what the skill's line costs.
func (c *Cost) Price() string {
	switch s := &c.Skill; {
	case c.Tokens > 0:
		return TokensLabel(c.Tokens)
	case !s.Enabled():
		return "off"
	case !s.ModelInvocable:
		return "not listed"
	}
	return "only with its files"
}

// Used says how often it ran, "" when that is not known.
func (c *Cost) Used() string {
	switch {
	case c.Uses < 0:
		return ""
	case c.Uses == 0:
		return "never used"
	case c.Uses == 1:
		return "used once"
	}
	return fmt.Sprintf("used %d times", c.Uses)
}

// CostSummary is the report's first lines.
func CostSummary(costs []Cost, uses *Uses) string {
	tokens, waste := 0, 0
	for i := range costs {
		tokens += costs[i].Tokens
		if costs[i].Waste {
			waste++
		}
	}
	text := fmt.Sprintf("Skills: %d. Their lines in every request: %s.", len(costs), TokensLabel(tokens))
	switch {
	case uses == nil:
		return text + "\nHow often they ran is not counted here."
	case uses.Since.IsZero():
		return text + "\nNo skill has run on this computer since the counting began."
	}
	return text + fmt.Sprintf("\nNever used but listed: %d, counted on this computer since %s.", waste, uses.Since.Local().Format("2006-01-02"))
}

// CostReport is /skill-doctor as text.
func CostReport(list []Skill, uses *Uses) string {
	costs := Costs(list, uses)
	if len(costs) == 0 {
		return "No skills of your own, so there is nothing to turn off."
	}
	var name, price, used int
	for i := range costs {
		c := &costs[i]
		name, price, used = max(name, len(c.Skill.Name)), max(price, len(c.Price())), max(used, len(c.Used()))
	}
	text, plugin := CostSummary(costs, uses)+"\n\n", ""
	for i := range costs {
		c := &costs[i]
		from := string(c.Skill.Scope)
		if c.Skill.Plugin != "" {
			from += " " + c.Skill.Plugin
			if plugin == "" {
				plugin = c.Skill.Plugin
			}
		}
		text += fmt.Sprintf("  %-*s  %-*s  %-*s  %s\n", name, c.Skill.Name, price, c.Price(), used, c.Used(), from)
	}
	text += fmt.Sprintf("\nTo turn one off, use /skills in the terminal app, or write in .onlybash/settings.local.json:\n"+
		"  {\"skillOverrides\": {%q: %q}}\n%q keeps the name without the description;\n%q leaves the skill to you alone.",
		costs[0].Skill.Name, ModeOff, ModeNameOnly, ModeUserOnly)
	if plugin != "" {
		text += "\nAll skills of a plugin: onlybash plugin disable " + plugin
	}
	return text
}
