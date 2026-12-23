package main

import (
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"testing"
)

// TestStartupInitWork bounds what this project's package initialisers do.
// They run in every process, a shell completion or a hook included. The
// measure is allocations, which unlike time are the same on every run.
func TestStartupInitWork(t *testing.T) {
	t.Parallel()
	const perPackage, total = 300, 1000
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "GODEBUG=inittrace=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	sum := 0
	lines := regexp.MustCompile(`(?m)^init github\.com/jymchng/onlybash/(\S+) .* (\d+) allocs`).FindAllSubmatch(out, -1)
	for _, m := range lines {
		n, err := strconv.Atoi(string(m[2]))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("%5d %s", n, m[1])
		sum += n
		if n > perPackage {
			t.Errorf("%s makes %d allocations at start (limit %d): do the work on first use, as internal/lazyregexp does", m[1], n, perPackage)
		}
	}
	t.Logf("%5d in total", sum)
	if len(lines) == 0 {
		t.Fatalf("no init trace of this project's packages:\n%.2000s", out)
	}
	if sum > total {
		t.Errorf("the packages make %d allocations at start, limit %d", sum, total)
	}
}
