package config

import (
	"encoding/json"

	"github.com/jymchng/onlybash/internal/errs"
)

// AfterARun is own, the --settings layer that a conversation keeps, after a run
// of `onlybash -p` with the layer run: nothing of what run allows, and the rules
// and the sandbox with which it allowed less.
func AfterARun(own, run string) (string, error) {
	if run == "" || run == own {
		return own, nil
	}
	tight, _, err := WhatTightens(run)
	if err != nil {
		return "", err
	}
	less, mine, err := layers(tight, own)
	if err != nil {
		return "", err
	}
	for _, k := range neutralKeys {
		delete(less, k)
	}
	if rules, ok := less["permissions"].(map[string]any); ok { // the allow rules of own stay
		theirs, _ := mine["permissions"].(map[string]any)
		for _, k := range []string{"allow", "additionalDirectories"} {
			if v := theirs[k]; v != nil {
				rules[k] = v
			}
		}
	}
	if len(less) == 0 {
		return own, nil
	}
	data, err := json.Marshal(less)
	if err != nil {
		return "", errs.Errorf("--settings: %w", err)
	}
	return StricterTaskFlag(own, string(data))
}

// Within is the layer of a subagent that such a run started, when it goes on
// after the run: what allows something counts only where own has the same.
func Within(layer, own string) (string, error) {
	if layer == "" || layer == own {
		return layer, nil
	}
	theirs, mine, err := layers(layer, own)
	if err != nil {
		return "", err
	}
	both := map[string]any{}
	for k, v := range theirs {
		if same(v)(mine[k]) {
			both[k] = v
		}
	}
	a, _ := theirs["permissions"].(map[string]any)
	b, _ := mine["permissions"].(map[string]any)
	rules := map[string]any{}
	for _, k := range []string{"allow", "additionalDirectories"} {
		if l := common(list(a[k]), list(b[k])); len(l) > 0 {
			rules[k] = l
		}
	}
	if delete(both, "permissions"); len(rules) > 0 {
		both["permissions"] = rules
	}
	base := ""
	if len(both) > 0 {
		data, err := json.Marshal(both)
		if err != nil {
			return "", errs.Errorf("--settings: %w", err)
		}
		base = string(data)
	}
	return AfterARun(base, layer)
}

func layers(a, b string) (x, y map[string]any, err error) {
	x, y = map[string]any{}, map[string]any{}
	if a != "" {
		err = json.Unmarshal([]byte(a), &x)
	}
	if err == nil && b != "" {
		err = json.Unmarshal([]byte(b), &y)
	}
	if err != nil {
		return nil, nil, errs.Errorf("--settings: %w", err)
	}
	return x, y, nil
}
