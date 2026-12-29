package tui

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/skills"
)

// The skills that come with OnlyBash in the /skills panel: a group at its end,
// closed at first, so that the person's own stay in sight.

func bundledSkills(list []skills.Skill) []skills.Skill {
	return slices.DeleteFunc(slices.Clone(list), func(k skills.Skill) bool { return k.Scope != skills.ScopeBundled })
}

// bundledRows are the group's rows: its heading (nil), and the skills when it
// is open. A search (q, in lower case) shows those it finds, without a heading.
func (s *skillsSheet) bundledRows(q string) []*skills.Skill {
	if len(s.bundled) == 0 {
		return nil
	}
	var out []*skills.Skill
	if q == "" {
		if out = append(out, nil); !s.open {
			return out
		}
	}
	for i := range s.bundled {
		k := &s.bundled[i]
		if q == "" || strings.Contains(strings.ToLower(k.Name), q) || strings.Contains(strings.ToLower(k.Description), q) {
			out = append(out, k)
		}
	}
	return out
}

// openBundled opens the group from its heading, or closes it from anywhere in
// it, with the cursor on the heading.
func (s *skillsSheet) openBundled(open bool) {
	head := slices.Index(s.visible(), nil)
	if head < 0 || s.cursor < head || open && s.cursor != head {
		return
	}
	s.open, s.cursor = open, head
}

func (s *skillsSheet) bundledHeading(st *styles, on bool) string {
	text, hint := i18n.N(len(s.bundled), "%d bundled skill", "%d bundled skills"), i18n.T(" · → to open")
	if s.open {
		hint = i18n.T(" · ← to close")
	}
	if on {
		return "  " + st.cyan.Render("❯") + " " + st.cyan.Render(text) + st.dim.Render(hint)
	}
	return "    " + text + st.dim.Render(hint)
}
