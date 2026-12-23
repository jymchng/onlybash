package main

import (
	"testing"

	"github.com/jymchng/onlybash/internal/envvar"
)

// A --bg task is unattended and never carries the bypass switch (PRD-075).
func TestBackgroundMetadata(t *testing.T) {
	t.Setenv(envvar.SkipCriticalRm, "1")
	t.Setenv(envvar.SkipMountedRm, "1")
	md := backgroundMetadata("/p")
	if md["unattended"] != "true" || md["interactive"] != "true" || md["skip_critical_rm"] != "" || md["skip_mounted_rm"] != "true" {
		t.Errorf("%v", md)
	}
}
