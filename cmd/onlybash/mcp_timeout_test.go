package main

import (
	"strings"
	"testing"
)

func TestMCPTimeoutOfAnEntry(t *testing.T) {
	configHome(t)
	if code, out, errOut := run("mcp", "add", "--timeout", "90000", "slow", "no-such-program"); code != 0 {
		t.Fatalf("%s %s", out, errOut)
	}
	if _, out, _ := run("mcp", "get", "slow"); !strings.Contains(out, `"timeout": 90000`) {
		t.Errorf("get: %s", out)
	}
	for _, bad := range []string{"999", "1m", "-5000"} {
		if code, _, errOut := run("mcp", "add", "--timeout="+bad, "other", "x"); code != exitUsage || !strings.Contains(errOut, "at least 1000") {
			t.Errorf("%s: %d %s", bad, code, errOut)
		}
	}
	// One of another program's files is kept, and it is said that it does not count.
	const note = `its "timeout" is ignored: it must be a number of milliseconds, at least 1000`
	if code, _, errOut := run("mcp", "add-json", "short", `{"command":"no-such-program","timeout":500}`); code != 0 || !strings.Contains(errOut, note) {
		t.Errorf("add-json: %d %s", code, errOut)
	}
	if _, out, _ := run("mcp", "list"); !strings.Contains(out, "Warning: short: "+note) || strings.Contains(out, "Warning: slow") {
		t.Errorf("list: %s", out)
	}
	if _, out, _ := run("mcp", "get", "short"); !strings.Contains(out, note) || !strings.Contains(out, `"timeout": 500`) {
		t.Errorf("get: %s", out)
	}
}
