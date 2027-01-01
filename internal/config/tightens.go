package config

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/jymchng/onlybash/internal/errs"
)

// Keys of a --settings layer that neither allow anything nor take a rule, a hook
// or an instruction of the person away.
var neutralKeys = []string{"alwaysThinkingEnabled", "showThinkingSummaries", "workflowSizeGuideline", "autoCompact", "autoCompactTokens", "compactMethod",
	"compactKeepTokens", "maxOutputTokens", "promptCaching", "promptCacheTTL", "repeatCallNotice", "fallbackModel", "maxEffortLevel", "bashOutputMaxChars", "bashEditDiffEnabled"}

// boxTightens are the keys of a sandbox that make it stricter, with the values
// that do; nil stands for any. All others could open what a conversation's own
// sandbox closes, those too that nobody has thought of here.
var boxTightens = map[string][]any{
	"mode": {sandboxReadOnly, sandboxWorkspaceWrite}, "allowUnsandboxed": {false}, "autoAllow": {false}, "protectGit": {"all"}, "failIfUnavailable": {true},
	"filesystem.denyRead": nil, "filesystem.denyWrite": nil, "network.deniedDomains": nil, "network.strictAllowlist": {true}, "credentials.preset": {presetStandard},
}

// tightBox is what makes s stricter, nil for nothing, and the names of the rest.
func tightBox(s *SandboxSettings) (box map[string]any, left []string, err error) {
	given := *s
	if given.implied { // nobody wrote the one or the other
		given.FailIfUnavailable = nil
		if !given.On() {
			given.Mode = ""
		}
	}
	data, err := json.Marshal(given)
	if err != nil {
		return nil, nil, errs.Errorf("--settings: %w", err)
	}
	all := map[string]any{}
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, nil, errs.Errorf("--settings: %w", err)
	}
	var tight func(in map[string]any, under string) map[string]any
	tight = func(in map[string]any, under string) map[string]any {
		out := map[string]any{}
		for k, v := range in {
			name := under + k
			values, known := boxTightens[name]
			part, nested := v.(map[string]any)
			switch {
			case nested:
				if v := tight(part, name+"."); len(v) > 0 {
					out[k] = v
				}
				continue
			case name == "credentials.files":
				files, _ := v.([]any)
				hidden := slices.DeleteFunc(slices.Clone(files), func(f any) bool {
					entry, _ := f.(map[string]any)
					return entry["mode"] != modeDeny
				})
				if len(hidden) > 0 {
					out[k] = hidden
				}
				if len(hidden) == len(files) {
					continue
				}
			case known && (values == nil || slices.Contains(values, v)):
				out[k] = v
				continue
			}
			left = append(left, "sandbox."+name)
		}
		return out
	}
	if box = tight(all, ""); box["mode"] != nil {
		box["autoAllow"] = false // whether its commands run without a question is not its to say
	}
	if len(box) == 0 {
		box = nil
	}
	return box, left, nil
}

// WhatTightens is a --settings layer, as TaskFlag writes it, without what could
// allow more than the person's settings do, and the names of what is left out.
func WhatTightens(raw string) (out string, left []string, err error) {
	s, err := ParseTaskFlag(raw, false)
	if err != nil || s == nil {
		return "", nil, err
	}
	var box map[string]any
	if s.Sandbox != nil {
		if box, left, err = tightBox(s.Sandbox); err != nil {
			return "", nil, err
		}
		s.Sandbox = nil
	}
	if raw, err = s.TaskFlag(); err != nil {
		return "", nil, err
	}
	all, kept := map[string]any{}, map[string]any{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &all); err != nil {
			return "", nil, errs.Errorf("--settings: %w", err)
		}
	}
	if box != nil {
		kept["sandbox"] = box
	}
	for k, v := range all {
		switch {
		case k == "permissions":
			rules, _ := v.(map[string]any)
			tight := maps.Clone(rules)
			maps.DeleteFunc(tight, func(name string, v any) bool {
				no := name != "deny" && name != "ask" && v != true && v != "disable"
				if no {
					left = append(left, "permissions."+name)
				}
				return no
			})
			if len(tight) > 0 {
				kept[k] = tight
			}
		case slices.Contains(neutralKeys, k), v == false && slices.Contains(strictFalse, k),
			v == true && k != "disableAllHooks" && slices.Contains(strictTrue, k), slices.Contains(strictAll, k):
			kept[k] = v
		default:
			left = append(left, k)
		}
	}
	slices.Sort(left)
	if len(kept) == 0 {
		return "", left, nil
	}
	data, err := json.Marshal(kept)
	return string(data), left, err
}
