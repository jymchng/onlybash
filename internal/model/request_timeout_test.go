package model

import (
	"testing"
	"time"
)

// Card #467: the time a request waits for its answer to begin is Claude
// Code's: 10 minutes, and 0 takes the limit away.
func TestRequestTimeout(t *testing.T) {
	for v, want := range map[string]time.Duration{
		"": 10 * time.Minute, "90000": 90 * time.Second, "9e4": 90 * time.Second, "0": noTimeout, "soon": 10 * time.Minute, "99999999999": noTimeout,
	} {
		t.Setenv("API_TIMEOUT_MS", v)
		if got := requestTimeout(); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
}
