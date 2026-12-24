package tui

import "testing"

// The daemon hears that a prompt has piped text in it: a skill's commands do
// not take that as arguments.
func TestPipedInputMetadata(t *testing.T) {
	t.Parallel()
	if got := taskMetadata(&Options{PipedInput: true})["piped_input"]; got != "true" {
		t.Errorf("piped_input is %q", got)
	}
	if got, ok := taskMetadata(&Options{})["piped_input"]; ok {
		t.Errorf("piped_input is %q without piped text", got)
	}
}

// The switches about dangerous removals travel with each task (PRD-075).
func TestTaskMetadataRemovalSwitches(t *testing.T) {
	if md := taskMetadata(&Options{}); md["skip_critical_rm"] != "" || md["skip_mounted_rm"] != "" {
		t.Errorf("on by default: %v", md)
	}
	if md := taskMetadata(&Options{SkipCriticalRm: true, SkipMountedRm: true}); md["skip_critical_rm"] != "true" || md["skip_mounted_rm"] != "true" {
		t.Errorf("not sent: %v", md)
	}
}
