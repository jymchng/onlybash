package config

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestStricterTaskFlag(t *testing.T) {
	for _, c := range [][3]string{
		{``, ``, ``}, {`{"webTools":true}`, ``, `{"webTools":true}`}, {``, `{"webTools":false}`, `{"webTools":false}`},
		{`{"webTools":false,"language":"de"}`, `{"webTools":true,"language":"fr"}`, `{"webTools":false,"language":"fr"}`},
		{`{"disableAllHooks":true}`, `{"disableAllHooks":false}`, `{"disableAllHooks":true}`},
		{`{"permissions":{"allow":["Bash","Edit"],"deny":["Read(x)"]}}`, `{"permissions":{"allow":["Bash","WebFetch"],"ask":["Bash(y)"],"deny":["Read(z)"]}}`,
			`{"permissions":{"allow":["Bash"],"ask":["Bash(y)"],"deny":["Read(x)","Read(z)"]}}`},
		{``, `{"permissions":{"allow":["Bash"],"deny":["Edit"]}}`, `{"permissions":{"deny":["Edit"]}}`},
		{`{"permissions":{"disableBypassPermissionsMode":"disable"}}`, `{"permissions":{"deny":["Edit"]}}`, `{"permissions":{"disableBypassPermissionsMode":"disable","deny":["Edit"]}}`},
		{`{"permissions":{"deny":["Edit"]}}`, `{"language":"fr"}`, `{"permissions":{"deny":["Edit"]},"language":"fr"}`},
	} {
		got, err := StricterTaskFlag(c[0], c[1])
		var a, b any
		_, _ = json.Unmarshal([]byte(got), &a), json.Unmarshal([]byte(c[2]), &b)
		if err != nil || !reflect.DeepEqual(a, b) {
			t.Errorf("%s with %s: %s %v, want %s", c[0], c[1], got, err, c[2])
		}
	}
	got, err := StricterTaskFlag(`{"sandbox":{"mode":"read-only","allowUnsandboxed":false}}`, `{"sandbox":{"mode":"workspace-write"}}`)
	s, perr := ParseTaskFlag(got, false)
	if err != nil || perr != nil || s.Sandbox.ModeName() != "read-only" || s.Sandbox.AllowUnsandboxed == nil || *s.Sandbox.AllowUnsandboxed {
		t.Errorf("%s %v %v", got, err, perr)
	}
}
