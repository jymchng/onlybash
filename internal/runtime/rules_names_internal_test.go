package runtime

import "testing"

// A rule about a skill holds however its letters are stored: "ü" as one
// character or as "u" with two dots.
func TestRuleForASkillInAnotherAlphabet(t *testing.T) {
	const one, two = "pr\u00fcfen", "pru\u0308fen"
	for _, rule := range []string{one, two} {
		r := &PermissionRules{Deny: []string{"Skill(" + rule + ")"}}
		for _, called := range []string{one, two} {
			if d, _ := r.decideCall("skill", called, nil); d != ruleDeny {
				t.Errorf("Skill(%q) lets %q run", rule, called)
			}
		}
		if d, _ := r.decideCall("skill", "prufen", nil); d == ruleDeny {
			t.Errorf("Skill(%q) is about another skill", rule)
		}
	}
}
