package config

import "testing"

func TestCompactAt(t *testing.T) {
	for _, c := range [][3]int{
		{400_000, 1_000_000, 367_000}, {1_000_000, 1_000_000, 967_000}, // Claude Code's documented numbers
		{400_000, 0, 367_000}, {400_000, 200_000, 167_000}, {100_000, 200_000, 80_000},
		{0, 200_000, 0}, {400_000, 8_192, 367_000}, {400_000, 64_000, 51_200},
	} {
		if got := CompactAt(c[0], c[1]); got != c[2] {
			t.Errorf("threshold %d, window %d: %d, want %d", c[0], c[1], got, c[2])
		}
	}
	t.Setenv("ONLYBASH_AUTOCOMPACT_TOKENS", "190000")
	if CompactAt(190_000, 0) != 190_000 || CompactAt(190_000, 200_000) != 167_000 {
		t.Error("ONLYBASH_AUTOCOMPACT_TOKENS is not the size itself")
	}
	t.Setenv("ONLYBASH_DISABLE_1M_CONTEXT", "1")
	if KnownWindow(1_000_000) != 200_000 || KnownWindow(0) != 0 || KnownWindow(64_000) != 64_000 {
		t.Error("a window is not held at 200,000")
	}
}
