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
	"compactKeepTokens", "maxOutputTokens", "promptCaching", "promptCacheTTL", "repeatCallNotice", "fallbackModel", "maxEffortLevel", "outputStyle", "language",
	"attribution", "includeCoAuthoredBy", "bashOutputMaxChars", "bashEditDiffEnabled"}

// WhatTightens is a --settings layer, as TaskFlag writes it, without what could
// allow more than the person's settings do, and the names of what is left out.
func WhatTightens(raw string) (out string, left []string, err error) {
	s, err := ParseTaskFlag(raw, false)
	if err != nil || s == nil {
		return "", nil, err
	}
	if s.Sandbox != nil { // whether its commands run without a question is not its to say
		if s.Sandbox.AutoAllowed() {
			left = append(left, "sandbox.autoAllow")
		}
		box, no := *s.Sandbox, false
		box.AutoAllow = &no
		s.Sandbox = &box
	}
	if raw, err = s.TaskFlag(); err != nil || raw == "" {
		return "", left, err
	}
	all, kept := map[string]any{}, map[string]any{}
	if err := json.Unmarshal([]byte(raw), &all); err != nil {
		return "", nil, errs.Errorf("--settings: %w", err)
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
		case k == "sandbox", slices.Contains(neutralKeys, k), v == false && slices.Contains(strictFalse, k),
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
