package main

import (
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/runtime"
)

// resumedCall is what a resumed print-mode run without a prompt begins with:
// the prompt that the list of turns shows. The conversation must end with a
// call that a hook put off, or a hook must supply the prompt.
func resumedCall(entries []map[string]any, hook string) (string, error) {
	for i := len(entries) - 1; i >= 0 && entries[i]["role"] == "tool"; i-- {
		if text, _ := entries[i]["content"].(string); strings.Contains(text, runtime.DeferredNote) {
			return "Go on with the call that waits.", nil
		}
	}
	if hook == "" {
		return "", errs.Errorf("input must be provided either through stdin or as a prompt argument when using --print")
	}
	return hook, nil
}
