package termtext

import "github.com/jymchng/onlybash/internal/lazyregexp"

// keys find what looks like a credential wherever it stands.
var keys = []struct {
	re   *lazyregexp.Regexp
	with string
}{
	{lazyregexp.New(`-----BEGIN [A-Z ]*PRIVATE KEY-----.*`), `(hidden)`},
	{lazyregexp.New(`\b(?:sk|pk|rk|ghp|gho|ghu|ghs|ghr|github_pat|glpat|xox[abeoprs]|AIza|AKIA|ASIA|eyJ)[-_A-Za-z0-9.]{12,}`), `(hidden)`},
	{lazyregexp.New(`://[^/\s@"]+@`), `://(hidden)@`},
}

// HideKeys is a line of text without what looks like a key, a token or the
// login in an address.
func HideKeys(line string) string {
	for _, k := range keys {
		line = k.re.ReplaceAllString(line, k.with)
	}
	return line
}
