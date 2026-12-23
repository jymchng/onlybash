package tui

import "testing"

// The switches about dangerous removals travel with each task (PRD-075).
func TestTaskMetadataRemovalSwitches(t *testing.T) {
	if md := taskMetadata(Options{}); md["skip_critical_rm"] != "" || md["skip_mounted_rm"] != "" {
		t.Errorf("on by default: %v", md)
	}
	if md := taskMetadata(Options{SkipCriticalRm: true, SkipMountedRm: true}); md["skip_critical_rm"] != "true" || md["skip_mounted_rm"] != "true" {
		t.Errorf("not sent: %v", md)
	}
}
