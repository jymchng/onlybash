package config

import "testing"

func TestCompactWithin(t *testing.T) {
	for _, c := range [][3]int{
		{400_000, 0, 400_000}, {400_000, 200_000, 160_000}, {100_000, 200_000, 100_000},
		{400_000, 1_000_000, 400_000}, {0, 200_000, 0}, {400_000, 8_192, 400_000},
	} {
		if got := CompactWithin(c[0], c[1]); got != c[2] {
			t.Errorf("threshold %d, window %d: %d, want %d", c[0], c[1], got, c[2])
		}
	}
	t.Setenv("ONLYBASH_DISABLE_1M_CONTEXT", "1")
	if KnownWindow(1_000_000) != 200_000 || KnownWindow(0) != 0 || KnownWindow(64_000) != 64_000 {
		t.Error("a window is not held at 200,000")
	}
}
