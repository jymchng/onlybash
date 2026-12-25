package config

import "strings"

// carveMark divides a path rule's pattern from the patterns carved out of it.
const carveMark = "\x00"

// CarveOut puts what a "!" path rule carves out into the rules before it, as
// in Claude Code: after Read(*.env), Read(!sample.env) leaves sample.env out.
// rules are one source's deny or ask list: what one file carves out never
// touches a rule of another. Only rules for "path" and "./path" have
// something carved out, and not those for all that is in a folder. RuleText
// is the way back.
func CarveOut(rules []string) []string {
	var out []string // nil: nothing to do
	for i, rule := range rules {
		name, spec := pathRule(rule)
		spec, not := strings.CutPrefix(spec, "!")
		if !not || spec == "" || strings.HasPrefix(spec, "~/") || strings.HasPrefix(spec, "//") {
			continue
		}
		if out == nil {
			out = append(out, rules...)
		}
		for j, before := range out[:i] {
			n, s := pathRule(before)
			whole, _, _ := strings.Cut(s, carveMark)
			if !strings.EqualFold(n, name) || s == "" || s == "*" || strings.ContainsRune("!/~", rune(s[0])) || strings.HasSuffix(whole, "**") || strings.HasSuffix(whole, "/") {
				continue
			}
			out[j] = n + "(" + s + carveMark + spec + ")"
		}
	}
	if out == nil {
		return rules
	}
	return out
}

// pathRule splits a Read, Edit or Write rule; both are "" for another one.
func pathRule(rule string) (name, spec string) {
	name, spec, _ = strings.Cut(strings.TrimSpace(rule), "(")
	switch name = strings.TrimSpace(name); strings.ToLower(name) {
	case "read", "edit", "write":
		return name, strings.TrimSuffix(spec, ")")
	}
	return "", ""
}

// CarvedOut splits the pattern of a rule from CarveOut.
func CarvedOut(spec string) (pattern string, not []string) {
	all := strings.Split(spec, carveMark)
	return all[0], all[1:]
}

// RuleText is the rule as the person wrote it.
func RuleText(rule string) string {
	if rule, _, carved := strings.Cut(rule, carveMark); carved {
		return rule + ")"
	}
	return rule
}
