package runtime

import (
	"path/filepath"
	"time"
)

// What a client reads to say in the person's language why a call did not run,
// or why a turn ended at a limit (card #534). What the model is told, and the
// error of the turn, stay as they are.

// why puts the reason of a refusal into the result, in parts: who refused,
// and then pairs of a name and a text, of which empty ones are left out.
func (r *toolResult) why(by string, pairs ...string) {
	r.refusal = map[string]any{"by": by}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			r.refusal[pairs[i]] = truncateRunes(pairs[i+1], hookTextMax)
		}
	}
}

// byHook is why for a hook: text is its reason as the model is told it, which
// says whether it is cut and where the rest is.
func (r *toolResult) byHook(text, path string) {
	r.why("hook", "path", path)
	if text != "" {
		r.refusal["reason"] = text
	}
}

// byRule is why for a deny rule: source is its settings file, or from says in
// words where else it stands, such as an agent file or a skill.
func (r *toolResult) byRule(rules *PermissionRules, rule string) {
	where := "source"
	if !filepath.IsAbs(rules.source(rule)) {
		where = "from"
	}
	r.why("rule", "rule", rule, where, rules.source(rule))
}

// limitOver says which limit a turn ended at, nil when none of them is over.
// kind is cost, tokens or time; session is set for the budget of the whole
// conversation.
func (m *BudgetMeter) limitOver(now time.Time) map[string]any {
	for up := m; up != nil; up = up.within {
		if used, limit := up.spent(); limit > 0 && used >= limit {
			return map[string]any{"kind": "cost", "used": used, "max": limit, "session": up.session != nil}
		}
	}
	if used := m.Usage().Total(); m.exec.MaxTokens > 0 && used >= m.exec.MaxTokens {
		return map[string]any{"kind": "tokens", "used": used, "max": m.exec.MaxTokens}
	}
	if most := int64(m.exec.MaxRuntimeSec); most > 0 && m.elapsed(now) >= time.Duration(most)*time.Second {
		return map[string]any{"kind": "time", "used": int64(m.elapsed(now) / time.Second), "max": most}
	}
	return nil
}
