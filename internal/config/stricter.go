package config

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/jymchng/onlybash/internal/errs"
)

// Of these keys of a --settings layer the stricter value wins, true or false,
// and of these lists all counts, or only what is in both. For permissions and
// sandbox see StricterTaskFlag; of every other key the later layer's counts.
var (
	strictTrue  = []string{"disableSkillShellExecution", "disableWorkflows", "disableAllHooks", "disableBundledSkills"}
	strictFalse = []string{"webTools", "sandboxNetwork", "enableWorkflows", "spawnSessions", "enableAllProjectMcpServers"}
	strictAll   = []string{"deniedMcpServers", "disabledMcpServers", "disabledMcpjsonServers"}
	strictBoth  = []string{"allowedMcpServers", "enabledMcpjsonServers"}
)

// StricterTaskFlag is a --settings layer, as TaskFlag writes it, that allows
// no more than either of two: that of a run, and the one its conversation has
// now, whose other keys go before the run's. An "" is no layer.
func StricterTaskFlag(own, now string) (string, error) {
	if now == "" || now == own {
		return own, nil
	}
	a, err := ParseTaskFlag(own, false)
	if err != nil {
		return "", err
	}
	b, err := ParseTaskFlag(now, false)
	if err != nil {
		return "", err
	}
	if a == nil {
		a = &Settings{}
	}
	mine, theirs := map[string]any{}, map[string]any{}
	for raw, m := range map[string]map[string]any{own: mine, now: theirs} {
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &m); err != nil {
				return "", errs.Errorf("--settings: %w", err)
			}
		}
	}
	out := maps.Clone(mine)
	maps.Copy(out, theirs)
	for want, keys := range map[bool][]string{true: strictTrue, false: strictFalse} {
		for _, k := range keys {
			if mine[k] == want || theirs[k] == want {
				out[k] = want
			}
		}
	}
	for _, k := range strictAll {
		if x, y := list(mine[k]), list(theirs[k]); x != nil && y != nil {
			out[k] = union(x, y)
		}
	}
	for _, k := range strictBoth {
		if x, y := list(mine[k]), list(theirs[k]); x != nil && y != nil {
			out[k] = common(x, y)
		}
	}
	if b.Sandbox != nil {
		out["sandbox"] = a.Sandbox.tightened(b.Sandbox)
	} else if a.Sandbox != nil { // what is in now does not count
		out["sandbox"] = mine["sandbox"]
	}
	if _, ok := theirs["permissions"]; ok {
		out["permissions"] = stricterPermissions(mine["permissions"], theirs["permissions"])
	}
	data, err := json.Marshal(out)
	if err != nil {
		return "", errs.Errorf("--settings: %w", err)
	}
	_, err = ParseTaskFlag(string(data), false)
	return string(data), err
}

func stricterPermissions(own, now any) map[string]any {
	a, _ := own.(map[string]any)
	b, _ := now.(map[string]any)
	out := maps.Clone(a)
	if out == nil {
		out = map[string]any{}
	}
	maps.Copy(out, b)
	for k, v := range a { // that something is forbidden stays
		if v == true || v == "disable" {
			out[k] = v
		}
	}
	for _, k := range []string{"deny", "ask"} {
		if all := union(list(a[k]), list(b[k])); len(all) > 0 {
			out[k] = all
		}
	}
	for _, k := range []string{"allow", "additionalDirectories"} {
		if delete(out, k); len(common(list(a[k]), list(b[k]))) > 0 {
			out[k] = common(list(a[k]), list(b[k]))
		}
	}
	return out
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func same(x any) func(any) bool {
	a, _ := json.Marshal(x)
	return func(y any) bool {
		b, _ := json.Marshal(y)
		return string(a) == string(b)
	}
}

func union(a, b []any) []any {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.ContainsFunc(out, same(x)) {
			out = append(out, x)
		}
	}
	return out
}

func common(a, b []any) []any {
	return slices.DeleteFunc(append([]any{}, a...), func(x any) bool { return !slices.ContainsFunc(b, same(x)) })
}
