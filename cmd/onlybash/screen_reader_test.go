package main

import (
	"testing"

	"github.com/jymchng/onlybash/internal/envvar"
)

// The flag wins over the environment, and that over the setting; 0 in the
// environment turns the mode off.
func TestScreenReaderPrecedence(t *testing.T) {
	for _, c := range []struct {
		flag, setting bool
		own, cc       string
		want          string
	}{
		{want: ""},
		{setting: true, want: "settings"},
		{setting: true, cc: "1", want: "env"},
		{setting: true, own: "0", want: ""},
		{own: "0", cc: "1", want: ""}, // our own name goes first
		{own: "true", want: "env"},
		{flag: true, own: "0", want: "flag"},
	} {
		t.Setenv(envvar.ScreenReader, c.own)
		t.Setenv(envvar.ScreenReaderCC, c.cc)
		if got := screenReader(c.flag, c.setting); got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}
