package config

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
)

// AutoModeLists are the lists of autoMode, in the order /permissions shows.
var AutoModeLists = []string{"hard_deny", "soft_deny", "allow", "environment"}

func autoModeList(r *core.AutoModeRules, list string) []string {
	switch list {
	case "hard_deny":
		return r.HardDeny
	case "soft_deny":
		return r.SoftDeny
	case "allow":
		return r.Allow
	}
	return r.Environment
}

// AutoModeEntries are the entries of autoMode that count, list by list: from
// the user's settings (unless sources leaves them out), --settings and the
// managed settings. A project's files have none.
func AutoModeEntries(sources []string, flag ...*Settings) []PermissionRule {
	var out []PermissionRule
	for _, list := range AutoModeLists {
		for _, at := range [][2]string{{ScopeUser, SettingsPath()}, {ScopeFlag, FlagPath}, {ScopeManaged, ManagedSettingsPath()}} {
			if at[0] == ScopeUser && len(sources) > 0 && !slices.Contains(sources, SourceUser) || at[0] == ScopeFlag && flagLayer(flag) == nil {
				continue
			}
			s, err := readLayerOr(at[1], flag, readKnownLayer)
			if err != nil || s == nil || s.Permissions == nil {
				continue
			}
			for _, text := range autoModeList(&s.Permissions.AutoMode, list) {
				out = append(out, PermissionRule{List: list, Rule: text, Scope: at[0], Path: at[1]})
			}
		}
	}
	return out
}

// HasAutoMode reports whether the user's settings.json has an autoMode.
func HasAutoMode() (bool, error) {
	s, err := readKnown(SettingsPath())
	return err == nil && s.AutoMode != nil, err
}

// EditAutoModeEntry adds an entry to a list of autoMode in the user's
// settings, or removes it. The first entry of a list brings "$defaults"
// along: without it the list would replace the built-in one. It reports
// whether the file changed.
func EditAutoModeEntry(list, text string, add bool) (bool, error) {
	if text = strings.TrimSpace(text); !slices.Contains(AutoModeLists, list) || text == "" {
		return false, errs.Errorf("autoMode has the lists %s", strings.Join(AutoModeLists, ", "))
	}
	first := !slices.ContainsFunc(AutoModeEntries(nil), func(r PermissionRule) bool { return r.List == list })
	changed := false
	err := editSettingsAt(SettingsPath(), "autoMode", func(raw map[string]any) {
		auto, _ := raw["autoMode"].(map[string]any)
		if auto == nil {
			auto = map[string]any{}
		}
		cur, _ := auto[list].([]any)
		at := slices.IndexFunc(cur, func(v any) bool { s, _ := v.(string); return strings.TrimSpace(s) == text })
		switch {
		case add && at < 0:
			if first && text != core.AutoModeDefaults {
				cur = append(cur, core.AutoModeDefaults)
			}
			cur, changed = append(cur, text), true
		case !add && at >= 0:
			cur, changed = slices.Delete(cur, at, at+1), true
		}
		if auto[list] = cur; len(cur) == 0 {
			delete(auto, list)
		}
		if raw["autoMode"] = auto; len(auto) == 0 {
			delete(raw, "autoMode")
		}
	})
	return changed && err == nil, err
}
