package skills

import (
	"cmp"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Uses is how often each skill ran on this computer, by its name, since the
// counting began, and the day of the last time. Nothing else about a use is
// kept.
type Uses struct {
	Since time.Time         `json:"since,omitzero"`
	Count map[string]int    `json:"count,omitempty"`
	Last  map[string]string `json:"last,omitempty"` // 2026-12-29
}

// idleAfter is after how long without a use a plugin is named.
const idleAfter = 30 * 24 * time.Hour

// Add counts one use.
func (u *Uses) Add(name string, now time.Time) {
	if u.Since.IsZero() {
		u.Since = now.UTC().Truncate(time.Second)
	}
	if u.Count == nil {
		u.Count = map[string]int{}
	}
	if u.Last == nil {
		u.Last = map[string]string{}
	}
	u.Count[name]++
	u.Last[name] = now.Format(time.DateOnly)
}

// IdlePlugins are the plugins none of whose skills ran lately. A skill whose
// uses were counted before the day was kept says nothing, and so does a plugin
// without skills.
func IdlePlugins(costs []Cost, uses *Uses, now time.Time) (idle []string) {
	if uses == nil || uses.Since.IsZero() || now.Sub(uses.Since) < idleAfter {
		return nil
	}
	busy, from := map[string]bool{}, now.Add(-idleAfter).Format(time.DateOnly)
	for i := range costs {
		s := &costs[i].Skill
		if s.Plugin != "" {
			busy[s.Plugin] = busy[s.Plugin] || uses.Count[s.Name] > 0 && (uses.Last[s.Name] == "" || uses.Last[s.Name] >= from)
		}
	}
	for p, b := range busy {
		if !b {
			idle = append(idle, p)
		}
	}
	sort.Strings(idle)
	return idle
}

// Cost is one skill in the report of /skill-doctor.
type Cost struct {
	Skill  Skill
	Tokens int  // of its line in every request, 0 when it has none
	Uses   int  // -1: not known
	Waste  bool // it has a line, and never ran
	Cut    bool // its description is shortened in the line
}

// Costs are the person's own skills, those that cost something and never ran
// first, and of these the dearest. As in Claude Code the bundled ones and the
// administrator's are not in it. uses is nil where nobody counts.
func Costs(list []Skill, uses *Uses) []Cost {
	out, most := []Cost{}, listedLength(Listed(list))
	for i := range list {
		s := &list[i]
		if s.Scope == ScopeBundled || s.Scope == ScopeManaged || s.Workflow {
			continue
		}
		c := Cost{Skill: *s, Uses: -1}
		if s.ListedToModel() && s.Paths == "" && s.Folder == "" {
			line := s.lineWithin(most)
			c.Tokens, c.Cut = (len(line)+3)/4, line != s.ListingLine()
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
	tokens, waste, cut := 0, 0, 0
	for i := range costs {
		tokens += costs[i].Tokens
		if costs[i].Waste {
			waste++
		}
		if costs[i].Cut {
			cut++
		}
	}
	text := fmt.Sprintf("Skills: %d. Their lines in every request: %s.", len(costs), TokensLabel(tokens))
	if cut > 0 {
		text += "\n" + cutNote(cut)
	}
	switch {
	case uses == nil:
		return text + "\nHow often they ran is not counted here."
	case uses.Since.IsZero():
		return text + "\nNo skill has run on this computer since the counting began."
	}
	text += fmt.Sprintf("\nNever used but listed: %d, counted on this computer since %s.", waste, uses.Since.Local().Format("2006-01-02"))
	if idle := IdlePlugins(costs, uses, time.Now()); len(idle) > 0 {
		text += "\nPlugins with no skill used in the last 30 days: " + strings.Join(idle, ", ") + "."
	}
	return text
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
