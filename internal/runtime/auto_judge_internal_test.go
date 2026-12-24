package runtime

import (
	"strings"
	"testing"
)

// What is cut away is named, so that a long script does not look harmless.
func TestTheJudgeIsToldWhatItDoesNotSee(t *testing.T) {
	if s := cutForJudge(strings.Repeat("é", 1000)+"rm -rf ~", 1999); !strings.HasSuffix(s, "é\n[CUT HERE: 9 more bytes that you cannot see]") {
		t.Fatalf("%q", s[len(s)-80:])
	}
	if s := cutForJudge("short", 5); s != "short" {
		t.Fatal(s)
	}
}
