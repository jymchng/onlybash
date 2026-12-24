package agentdefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// FlagPath stands for a file in what --agents defines.
const FlagPath = "--agents"

// ParseJSON reads the value of --agents: an object with a definition per name,
// with the fields of an agent file and its text as "prompt". "" is an empty set.
func ParseJSON(raw string) (set Set) {
	if strings.TrimSpace(raw) == "" {
		return set
	}
	bad := func(name string, err error) {
		set.Problems = append(set.Problems, Problem{Name: name, Path: FlagPath, Error: err.Error()})
	}
	var all map[string]map[string]any
	if err := json.Unmarshal([]byte(raw), &all); err != nil || all == nil {
		if wrong := new(json.UnmarshalTypeError); err == nil || errors.As(err, &wrong) {
			bad("", errs.Errorf("expected an object with an object for each agent"))
		} else {
			bad("", errs.Errorf("invalid JSON: %w", err))
		}
		return set
	}
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		def, err := fromJSON(name, all[name])
		if key := strings.ToLower(name); seen[key] {
			err = errs.Errorf("the name is given twice")
		} else {
			seen[key] = true
		}
		if err != nil {
			bad(cut(oneLine(name), 80), err)
			continue
		}
		def.Scope, def.Path = ScopeFlag, FlagPath
		set.Definitions = append(set.Definitions, def)
	}
	return set
}

func fromJSON(name string, fields map[string]any) (Definition, error) {
	switch {
	case strings.HasPrefix(name, "-"):
		return Definition{}, errs.Errorf("agent names must not start with '-'")
	case !nameRE.MatchString(name):
		return Definition{}, errs.Errorf("a name has letters, digits, - and _, at most 64")
	}
	meta := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(fields)) {
		_, want := restrictingField(k + ":")
		if want != "" && k != want {
			return Definition{}, errs.Errorf("unknown field %q: did you mean %s?", k, want)
		}
		switch k {
		case "name", "color", "experimental":
			continue // ignored, as in Claude Code
		case "description", "prompt", "model", "effort", "isolation", "permissionMode", "tools", "disallowedTools":
		default:
			meta[k] = ""
			continue
		}
		switch v := fields[k].(type) {
		case string:
			meta[k] = v
			continue
		case []any:
			if want != "tools" && want != "disallowedTools" {
				break
			}
			list := make([]string, 0, len(v))
			for _, item := range v {
				s, ok := item.(string)
				if !ok || strings.Count(s, "(") != strings.Count(s, ")") {
					return Definition{}, errs.Errorf("%s: %s is not a tool name or rule", k, cut(fmt.Sprintf("%q", fmt.Sprint(item)), 80))
				}
				list = append(list, s)
			}
			meta[k] = strings.Join(list, ", ")
			continue
		}
		if want == "tools" || want == "disallowedTools" {
			return Definition{}, errs.Errorf("%s must be a list or text", k)
		}
		return Definition{}, errs.Errorf("%s must be text", k)
	}
	body := meta["prompt"]
	delete(meta, "prompt")
	return define(name, meta, body)
}

// Over puts the definitions of s before those of under with the same name.
func (s Set) Over(under Set) Set {
	taken := map[string]bool{}
	for _, d := range s.Definitions {
		taken[strings.ToLower(d.Name)] = true
	}
	for _, p := range s.Problems {
		taken[strings.ToLower(p.Name)] = true
	}
	delete(taken, "")
	out := Set{Definitions: slices.Clone(s.Definitions), Problems: slices.Clone(s.Problems)}
	for _, d := range under.Definitions {
		if !taken[strings.ToLower(d.Name)] {
			out.Definitions = append(out.Definitions, d)
		}
	}
	for _, p := range under.Problems {
		if p.Name == "" || !taken[strings.ToLower(p.Name)] {
			out.Problems = append(out.Problems, p)
		}
	}
	slices.SortStableFunc(out.Definitions, func(a, b Definition) int { return strings.Compare(a.Name, b.Name) })
	return out
}
