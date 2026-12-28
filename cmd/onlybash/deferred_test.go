package main

import (
	"testing"

	"github.com/jymchng/onlybash/internal/runtime"
)

func TestResumedCall(t *testing.T) {
	waits := map[string]any{"role": "tool", "content": `{"ok":false,"error":"` + runtime.DeferredNote + `"}`}
	other := map[string]any{"role": "tool", "content": "{}"}
	said := map[string]any{"role": "assistant", "content": "ok"}
	for name, c := range map[string]struct {
		entries    []map[string]any
		hook, want string
	}{
		"waits":              {[]map[string]any{said, waits}, "", "Go on with the call that waits."},
		"beside other calls": {[]map[string]any{said, waits, other}, "hook", "Go on with the call that waits."},
		"dropped":            {[]map[string]any{said, waits, said}, "", ""},
		"a hook begins":      {[]map[string]any{said}, "hook", "hook"},
		"nothing":            {nil, "", ""},
	} {
		if got, err := resumedCall(c.entries, c.hook); got != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}
