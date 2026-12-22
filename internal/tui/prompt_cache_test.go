package tui

import (
	"strings"
	"testing"
)

func TestPromptCacheText(t *testing.T) {
	if got := promptCacheText(0, 0, 0); got != "no requests yet" {
		t.Fatal(got)
	}
	if got := promptCacheText(100, 0, 0); got != "not reported by this provider" {
		t.Fatal(got)
	}
	if got := promptCacheText(50, 900, 50); !strings.HasPrefix(got, "90% read from cache") {
		t.Fatal(got)
	}
}
