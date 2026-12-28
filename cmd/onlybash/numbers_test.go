package main

import (
	"bytes"
	"strings"
	"testing"
)

// Card #467: a number that cannot be read is named, not passed over.
func TestDoctorNamesUnreadNumbers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", home)
	t.Chdir(t.TempDir())
	t.Setenv("ONLYBASH_PROVIDER", "fake")
	t.Setenv("MCP_TIMEOUT", "30s")
	t.Setenv("ONLYBASH_MAX_OUTPUT_TOKENS", "many")
	t.Setenv("BASH_MAX_TIMEOUT_MS", "6e5")
	t.Setenv("ONLYBASH_AUTOCOMPACT_TOKENS", "off")
	var out bytes.Buffer
	runCLI([]string{"doctor"}, &out, &out)
	for name, named := range map[string]bool{"MCP_TIMEOUT": true, "ONLYBASH_MAX_OUTPUT_TOKENS": true, "BASH_MAX_TIMEOUT_MS": false, "ONLYBASH_AUTOCOMPACT_TOKENS": false} {
		if strings.Contains(out.String(), "- "+name+" is not a number") != named {
			t.Errorf("%s named %t:\n%s", name, !named, out.String())
		}
	}
}
