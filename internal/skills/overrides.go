package skills

import (
	"fmt"
	"strings"
)

// Overrides, as Claude Code's skillOverrides setting: the /skills panel
// cycles a skill through on → name-only → user-invocable-only → off.
const (
	// ModeNameOnly lists the skill to the model by name alone, without its
	// description, to save context.
	ModeNameOnly = "name-only"
	// ModeUserOnly hides the skill from the model; the user can still run
	// it as /<name>.
	ModeUserOnly = "user-invocable-only"
	// ModeOff disables the skill.
	ModeOff = "off"
)

// Modes is the order Space cycles through in /skills ("" is on).
var Modes = []string{"", ModeNameOnly, ModeUserOnly, ModeOff}

// NextMode is the mode after m in the cycle.
func NextMode(m string) string {
	for i, x := range Modes {
		if x == m {
			return Modes[(i+1)%len(Modes)]
		}
	}
	return ""
}

// ValidMode reports whether m is an override value.
func ValidMode(m string) bool {
	for _, x := range Modes {
		if x == m && m != "" {
			return true
		}
	}
	return false
}

// ApplyOverrides sets each skill's Mode from overrides (name → mode) and
// applies it: user-invocable-only clears ModelInvocable. Unknown values are
// ignored.
func ApplyOverrides(list []Skill, overrides map[string]string) []Skill {
	out := make([]Skill, len(list))
	for i, s := range list {
		m := overrides[s.Name]
		if m == "" && s.Added != "" { // "cli:verify" follows verify, as those of Below do
			m = overrides[s.Name[strings.LastIndex(s.Name, ":")+1:]]
		}
		if ValidMode(m) {
			s.Mode = m
			if m == ModeUserOnly {
				s.ModelInvocable = false
			}
		}
		out[i] = s
	}
	return out
}

// Enabled reports whether the skill is on at all.
func (s Skill) Enabled() bool { return s.Mode != ModeOff }

// ListedToModel reports whether the model sees the skill.
func (s Skill) ListedToModel() bool { return s.Enabled() && s.ModelInvocable }

// ListingLine is the skill's line in the skill tool's description.
func (s Skill) ListingLine() string {
	if s.Mode == ModeNameOnly {
		return "- " + s.Name + "\n"
	}
	return s.fullLine()
}

func (s *Skill) fullLine() string {
	line := "- " + s.Name + ": " + strings.Join(strings.Fields(s.Description), " ")
	if s.WhenToUse != "" {
		line += " " + s.WhenToUse
	}
	if s.Folder != "" {
		line += " [for files in " + s.Folder + "/]"
	}
	if s.Paths != "" {
		line += " [for files: " + oneLine(s.Paths, shownPaths) + "]"
	}
	return line + "\n"
}

// Tokens estimates the context the skill's full listing costs (about four
// bytes a token), as /skills shows it whatever the mode.
//
//go:noinline
func (s Skill) Tokens() int {
	return (len(s.fullLine()) + 3) / 4
}

// TokensLabel renders Tokens as Claude Code does: "< 20 tokens" or
// "~280 tokens" (rounded to tens).
func TokensLabel(n int) string {
	if n < 20 {
		return "< 20 tokens"
	}
	return fmt.Sprintf("~%d tokens", (n+5)/10*10)
}
