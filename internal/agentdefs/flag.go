package agentdefs

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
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

// isList are the fields that are a list, or text with commas.
var isList = map[string]bool{"tools": true, "disallowedTools": true, "skills": true, "mcpServers": true}

func fromJSON(name string, fields map[string]any) (Definition, error) {
	switch {
	case strings.HasPrefix(name, "-"):
		return Definition{}, errs.Errorf("agent names must not start with '-'")
	case !nameRE.MatchString(name):
		return Definition{}, errs.Errorf("a name has letters, digits, - and _, at most 256")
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
		case "description", "prompt", "model", "effort", "isolation", "permissionMode", "tools", "disallowedTools",
			"skills", "mcpServers", "memory", "maxTurns", "omitClaudeMd", "initialPrompt", "autoCompactWindow":
		default:
			meta[k] = ""
			continue
		}
		switch v := fields[k].(type) {
		case string:
			meta[k] = v
			continue
		case bool:
			if k == "omitClaudeMd" {
				meta[k] = strconv.FormatBool(v)
				continue
			}
		case float64:
			if k == "maxTurns" || k == "autoCompactWindow" {
				meta[k] = strconv.FormatFloat(v, 'f', -1, 64)
				continue
			}
		case map[string]any:
			if k == "mcpServers" {
				meta[k] = "{}" // written out
				continue
			}
		case []any:
			if !isList[k] {
				break
			}
			list := make([]string, 0, len(v))
			for _, item := range v {
				s, ok := item.(string)
				if _, object := item.(map[string]any); object && k == "mcpServers" {
					s, ok = "{}", true
				}
				if !ok || strings.Count(s, "(") != strings.Count(s, ")") {
					return Definition{}, errs.Errorf("%s: %s is not a tool name or rule", k, cut(fmt.Sprintf("%q", fmt.Sprint(item)), 80))
				}
				list = append(list, s)
			}
			meta[k] = strings.Join(list, ", ")
			continue
		}
		if isList[k] {
			return Definition{}, errs.Errorf("%s must be a list or text", k)
		}
		switch k {
		case "maxTurns", "autoCompactWindow":
			return Definition{}, errs.Errorf("%s must be a number", k)
		case "omitClaudeMd":
			return Definition{}, errs.Errorf("omitClaudeMd must be true or false")
		}
		return Definition{}, errs.Errorf("%s must be text", k)
	}
	body := meta["prompt"]
	delete(meta, "prompt")
	def, err := define(name, meta, body)
	if err == nil && writtenOut(meta["mcpServers"]) {
		def.readServers(json.Marshal(fields["mcpServers"]))
	}
	if _, given := meta["hooks"]; given && err == nil {
		def.Warnings = append(def.Warnings, "the field \"hooks\" has no effect here; --settings takes hooks for one conversation")
	}
	return def, err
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
	sort.SliceStable(out.Definitions, func(i, j int) bool { return out.Definitions[i].Name < out.Definitions[j].Name })
	return out
}
