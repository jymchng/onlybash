package goalflow

import (
	"strings"
	"testing"
)

// The final summary is the answer to the person: no event shortens it.
func TestOutcomeSummaryWhole(t *testing.T) {
	long := "# Result\n\n" + strings.Repeat("- a finding with its evidence\n", 300)
	if got := Outcome(&Context{Summary: long, FailReason: long}); got["summary"] != long || len(got["fail_reason"].(string)) > EventTextLimit+3 {
		t.Fatalf("summary %d of %d bytes, reason %d", len(got["summary"].(string)), len(long), len(got["fail_reason"].(string)))
	}
}
