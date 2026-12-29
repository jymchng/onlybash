package main

import (
	"runtime/debug"
	"testing"
)

func TestVersionOfGoInstall(t *testing.T) {
	for _, c := range []struct{ built, module, want string }{
		{"dev", "v0.8.209", "0.8.209"},
		{"0.8.210", "v0.8.209", "0.8.210"}, // the build's own word counts
		{"dev", "(devel)", "dev"},
		{"dev", "", "dev"},
		{"dev", "v0.8.210-0.20261229074300-02a7f649d3c1", "dev"},
		{"dev", "v0.8.209+dirty", "dev"},
	} {
		if got := versionOf(c.built, &debug.BuildInfo{Main: debug.Module{Version: c.module}}); got != c.want {
			t.Errorf("built %q, module %q: %q, want %q", c.built, c.module, got, c.want)
		}
	}
	if got := versionOf("dev", nil); got != "dev" {
		t.Errorf("no build info: %q", got)
	}
}
