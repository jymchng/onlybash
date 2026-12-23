package main

import (
	"bytes"
	"strings"
	"testing"
)

// Every run goes through a server, which applies the permission rules, the
// hooks and the switches. There is no `run --local` beside it (card #164).
func TestRunHasNoLocalFlag(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	var out, errb bytes.Buffer
	if code := runCLI([]string{"run", "--local", "hi"}, &out, &errb); code != exitUsage || !strings.Contains(errb.String(), "-local") {
		t.Errorf("exit %d: %s%s", code, out.String(), errb.String())
	}
}
