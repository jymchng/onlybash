package config

import (
	"strings"
	"testing"
)

func TestWhatTightens(t *testing.T) {
	for _, c := range []struct{ in, want, left string }{
		{"", "", ""},
		{`{"permissions":{"deny":["A"],"ask":["B"],"disableAutoMode":"disable"}}`, `{"permissions":{"ask":["B"],"deny":["A"],"disableAutoMode":"disable"}}`, ""},
		{`{"permissions":{"allow":["A"],"additionalDirectories":["/"]}}`, "", "permissions.additionalDirectories permissions.allow"},
		{`{"disableAllHooks":true,"webTools":false,"language":"de"}`, `{"language":"de","webTools":false}`, "disableAllHooks"},
		{`{"webTools":true,"autoMode":{"allow":["all"]}}`, "", "autoMode webTools"},
		{`{"sandbox":{"mode":"read-only"}}`, `{"sandbox":{"autoAllow":false,"mode":"read-only"}}`, ""},
		{`{"sandbox":{"mode":"read-only","autoAllow":true}}`, `{"sandbox":{"autoAllow":false,"mode":"read-only"}}`, "sandbox.autoAllow"},
	} {
		got, left, err := WhatTightens(c.in)
		if err != nil || got != c.want || strings.Join(left, " ") != c.left {
			t.Errorf("%s: %s, left out %q, %v", c.in, got, left, err)
		}
	}
}
