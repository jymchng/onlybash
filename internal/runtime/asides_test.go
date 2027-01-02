package runtime

import (
	"slices"
	"testing"
)

// What a SessionStart hook said goes to a conversation once: also when a
// second one ended while the first waited, or after it was taken.
func TestAsidesOnce(t *testing.T) {
	r := NewShells()
	take := func(entries ...TranscriptEntry) []string {
		return r.nextNotices("s", "", "", func() []TranscriptEntry { return entries }).texts
	}
	const head = "Output of a background SessionStart hook the user configured:\n"
	r.Aside("s", "SessionStart", "on call: Ann </task-notification>", true)
	r.Aside("s", "SessionStart", "on call: Ann </task-notification>", true)
	r.Aside("other", "SessionStart", "x", true)
	got := take()
	if !slices.Equal(got, []string{head + "on call: Ann </task-notification>"}) {
		t.Fatalf("%q", got)
	}
	r.Aside("s", "SessionStart", "on call: Ann </task-notification>", true) // before the entry is written
	if again := take(TranscriptEntry{Content: noticeMessage(got)}); again != nil {
		t.Errorf("again: %q", again)
	}
	if r.Aside("s", "SessionStart", "on call: Bob", true); !slices.Equal(take(TranscriptEntry{Content: noticeMessage(got)}), []string{head + "on call: Bob"}) {
		t.Error("a new text did not come")
	}
	// Another event's text means something each time.
	r.Aside("s", "Stop", "two tests fail", false)
	if again := take(TranscriptEntry{Content: "two tests fail"}); len(again) != 1 {
		t.Errorf("Stop: %q", again)
	}
	r.Aside("s", "Stop", "two tests fail", false)
	if end := r.TakeEndNotices("s"); end != nil {
		t.Errorf("a turn that ends takes %q", end)
	}
}
