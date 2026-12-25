package pullrequest

import "testing"

func TestParse(t *testing.T) {
	for in, want := range map[string]Ref{
		"12": {Number: 12}, "#12": {Number: 12},
		"https://github.com/o/r/pull/7":                           {7, "https://github.com/o/r/pull/7", false},
		"https://GitHub.com/o/r/pull/7/files?w=1#diff":            {7, "https://github.com/o/r/pull/7", false},
		"https://gitlab.example.com/g/sub/r/-/merge_requests/123": {123, "https://gitlab.example.com/g/sub/r/-/merge_requests/123", true},
		"https://bitbucket.org/o/r/pull-requests/5/overview":      {5, "https://bitbucket.org/o/r/pull-requests/5", false},
		"": {}, "#": {}, "0": {}, "-3": {}, "#1x": {}, "feature": {}, "ssh://github.com/o/r/pull/7": {}, "https://github.com/o/r/issues/7": {},
		"https://github.com/o/r/pull/7x": {}, "https://github.com/o/r/pull/new/branch": {}, "../pull/7": {}, "99999999999": {},
	} {
		got, ok := Parse(in)
		if got != want || ok != (want.Number > 0) {
			t.Errorf("Parse(%q) = %+v, %v", in, got, ok)
		}
	}
	link := "https://github.com/o/r/pull/7"
	for in, want := range map[string]bool{"7": true, "#7": true, "70": false, link + "/files": true, "https://github.com/o/other/pull/7": false} {
		if r, _ := Parse(in); r.Names(link) != want {
			t.Errorf("%q names %s: %v", in, link, !want)
		}
	}
}

func TestCommands(t *testing.T) {
	for cmd, want := range map[string][2]bool{
		"gh pr create --fill": {true, false}, "cd x && gh pr comment 7 -b hi": {true, false}, "glab mr create": {true, false},
		"git push -u origin HEAD": {false, true}, "git add . && git -C sub push": {false, true}, "gh pr checkout 7": {false, true},
		"gh pr view 7": {}, "gh pr list": {}, "git status": {}, "digit push": {}, "gh pr created": {},
	} {
		if got := [2]bool{Works(cmd), Pushes(cmd)}; got != want {
			t.Errorf("%q: %v", cmd, got)
		}
	}
	out := "Creating pull request for x into main in o/r\n\nsee https://github.com/o/r/issues/3\nhttps://github.com/o/r/pull/8\n"
	if got := In(out); got != "https://github.com/o/r/pull/8" {
		t.Errorf("In: %q", got)
	}
	if got := In("remote: https://github.com/o/r/pull/new/x"); got != "" {
		t.Errorf("In: %q", got)
	}
}
