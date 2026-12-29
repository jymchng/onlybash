package runtime

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// What people wrote in thousands of conversations does not stay in the daemon, and
// what they wrote in one of long ago is still known when it goes on.
func TestTheJudgeKeepsTheWordsOfFewConversations(t *testing.T) {
	t.Parallel()
	modes := NewModes()
	judge := func(i int) *Judge {
		return &Judge{Conversation: fmt.Sprint("ses_", i), Earlier: func(session string, _ time.Time) []string {
			return []string{"earlier in " + session} // as the store tells it
		}}
	}
	for i := range 1000 {
		modes.hear(judge(i), fmt.Sprintf("words %d %s", i, strings.Repeat("x", 1000)))
	}
	kept := 0
	for _, s := range modes.said {
		kept += len(strings.Join(s.texts, ""))
	}
	if kept > 150_000 {
		t.Errorf("%d bytes of what people wrote are kept", kept)
	}
	if got := modes.heard(judge(999), "ses_999"); !slices.ContainsFunc(got, func(s string) bool { return strings.HasPrefix(s, "words 999") }) {
		t.Errorf("the newest conversation: %.60q", got)
	}
	modes.hear(judge(3), "go on")
	if got := modes.heard(judge(3), "ses_3"); !slices.Equal(got, []string{"earlier in ses_3", "go on"}) {
		t.Errorf("one of long ago that goes on: %.60q", got)
	}
}
