package sandbox

import (
	"os"
	"strings"
	"testing"
)

// attemptArg makes this binary try one thing from inside the sandbox that a
// shell cannot express (see attempt).
const attemptArg = "__attempt"

// TestMain lets this test binary be the sandbox helper or one attempt, and
// nothing else: a copy started for any other reason exits instead of running
// the tests again.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-test.") {
		if os.Args[1] == HelperArg {
			os.Exit(RunHelper(os.Args[2:]))
		}
		if os.Args[1] == attemptArg && len(os.Args) > 2 {
			os.Exit(attempt(os.Args[2], os.Args[3:]))
		}
		os.Exit(1)
	}
	os.Exit(m.Run())
}
