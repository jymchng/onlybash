package runtime

import "testing"

func TestParamMatches(t *testing.T) {
	const one = "repo:acme*"
	for _, c := range []struct {
		spec, input string
		want        bool
	}{
		{one, `{"repo":"acme-x"}`, true}, {one, `{"REPO":"Acme"}`, true}, {" repo : acme* ", `{"repo":" acme "}`, true},
		{one, `{"repo":"other"}`, false}, {one, `{"title":"acme"}`, false}, {one, `{}`, false}, {"repo:*", `{"title":"x"}`, false},
		{"repo:acme", `{"repo":"acme-x"}`, false}, {one, `{"in":{"repo":"acme"}}`, false},
		// Two of the same name, a list, an object.
		{one, `{"repo":"acme","repo":"x"}`, true}, {one, `{"repo":"x","repo":"acme"}`, true},
		{one, `{"repo":["x","acme-y"]}`, true}, {one, `{"repo":["x"]}`, false}, {one, `{"repo":[]}`, false},
		{one, `{"repo":{"a":1}}`, true}, {one, `{"repo":["x",{"a":1}]}`, true}, {one, `{"repo":[["x"]]}`, true},
		// Numbers and words of JSON.
		{"n:5", `{"n":5}`, true}, {"n:5", `{"n":5.0}`, true}, {"n:5", `{"n":50}`, false}, {"n:5", `{"n":"5"}`, true},
		{"draft:false", `{"draft":false}`, true}, {"draft:false", `{"draft":true}`, false},
		{"url:https://a.test/*", `{"url":"https://a.test/x"}`, true},
		// What cannot be read is refused, or asked about.
		{one, `{"repo":`, true}, {one, `[]`, true}, {one, ``, true}, {"repo", `{}`, true}, {":x", `{}`, true}, {"", `{}`, true}, {"*", `{}`, true},
	} {
		if got := paramMatches(c.spec, c.input); got != c.want {
			t.Errorf("%q with %s: %v", c.spec, c.input, got)
		}
	}
	// A rule for more than one tool has no parameter: every call, as before.
	for _, rule := range []string{"mcp__gh(repo:x)", "mcp__gh__*(repo:x)", "mcp__gh__get(*)", "mcp__gh__get()"} {
		if d, _ := (&PermissionRules{Deny: []string{rule}}).decide("mcp__gh__get", `{"repo":"y"}`, "/"); d != ruleDeny {
			t.Errorf("%s does not refuse", rule)
		}
	}
}
