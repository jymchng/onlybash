package termtext

import "testing"

func TestNameWithoutKeys(t *testing.T) {
	key := "sk-" + "abcdefghijklmnop1234"
	for prompt, want := range map[string]string{
		"use " + key + " for the tests":             "use (hidden) for the tests",
		"clone https://me:pw@git.example/x":         "clone https://(hidden)@git.example/x",
		"fix token: refresh, basic validation only": "fix token: refresh, basic validation only",
	} {
		if got := FirstWords(prompt); got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}
