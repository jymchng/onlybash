package config

import "testing"

func TestAfterARun(t *testing.T) {
	for _, c := range []struct{ name, own, run, want, within string }{
		{"nothing", ``, ``, ``, ``},
		{"no flags on the run", `{"permissions":{"allow":["A"]}}`, ``, `{"permissions":{"allow":["A"]}}`, ``},
		{"it allows", ``, `{"env":{"X":"1"},"hooks":{},"permissions":{"additionalDirectories":["/x"],"allow":["A"],"defaultMode":"bypassPermissions"}}`, ``, ``},
		{"it forbids too", ``, `{"permissions":{"allow":["A"],"deny":["B"]}}`, `{"permissions":{"deny":["B"]}}`, `{"permissions":{"deny":["B"]}}`},
		{"the conversation's own stay", `{"env":{"X":"1"},"permissions":{"allow":["A"],"deny":["B"]}}`, `{"env":{"X":"2"},"permissions":{"allow":["C"],"deny":["D"]}}`,
			`{"env":{"X":"1"},"permissions":{"allow":["A"],"deny":["B","D"]}}`, `{"permissions":{"deny":["D"]}}`},
		{"the same", `{"permissions":{"allow":["A"]}}`, `{"permissions":{"allow":["A","C"]}}`, `{"permissions":{"allow":["A"]}}`, `{"permissions":{"allow":["A"]}}`},
		{"what is neither", `{"maxOutputTokens":5000}`, `{"maxOutputTokens":9000,"webTools":false}`, `{"maxOutputTokens":5000,"webTools":false}`, `{"webTools":false}`},
		{"a sandbox", ``, `{"sandbox":{"mode":"read-only","autoAllow":true}}`, `{"sandbox":{"mode":"read-only","autoAllow":false}}`, `{"sandbox":{"mode":"read-only","autoAllow":false}}`},
		{"no sandbox", `{"sandbox":{"mode":"read-only"}}`, `{"sandbox":{"mode":"off"}}`, `{"sandbox":{"mode":"read-only"}}`, ``},
	} {
		if got, err := AfterARun(c.own, c.run); err != nil || got != c.want {
			t.Errorf("%s: %s %v, want %s", c.name, got, err, c.want)
		}
		if got, err := Within(c.run, c.own); err != nil || got != c.within {
			t.Errorf("%s, a subagent of the run: %s %v, want %s", c.name, got, err, c.within)
		}
	}
	for _, bad := range [][2]string{{"", "{"}, {"{", `{"webTools":false}`}} {
		if got, err := AfterARun(bad[0], bad[1]); err == nil {
			t.Errorf("%v: %s", bad, got)
		}
	}
}
