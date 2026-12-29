package config

import (
	"slices"
	"strings"
	"testing"
)

// Card #518: whose sandbox.excludedCommands count.
func TestExcludedCommands(t *testing.T) {
	const on, only = `{"sandbox":{"enabled":true,"excludedCommands":["mine *"]}}`, `{"sandbox":{"allowManagedExcludedCommandsOnly":true,"excludedCommands":["theirs *"]}}`
	for name, c := range map[string]struct {
		user, project, managed, flag string
		want                         []string
	}{
		"own":                     {user: on, want: []string{"mine *"}},
		"own form":                {user: strings.Replace(on, `"enabled":true`, `"mode":"read-only"`, 1), want: []string{"mine *"}},
		"a repository's":          {user: `{"sandbox":{"enabled":true}}`, project: on},
		"both":                    {user: on, managed: `{"sandbox":{"enabled":true,"excludedCommands":["theirs *"]}}`, want: []string{"mine *", "theirs *"}},
		"managed only":            {user: on, managed: only, want: []string{"theirs *"}},
		"managed only, by a user": {user: strings.Replace(on, `"enabled"`, `"allowManagedExcludedCommandsOnly":true,"enabled"`, 1), managed: `{"sandbox":{"excludedCommands":["theirs *"]}}`, want: []string{"mine *", "theirs *"}},
		"nothing leaves":          {user: on, managed: `{"sandbox":{"enabled":true,"allowUnsandboxedCommands":false}}`},
		"--settings":              {flag: on, want: []string{"mine *"}},
		"--settings, listed":      {user: `{"sandbox":{"excludedCommands":["mine *"]}}`, flag: `{"sandbox":{"enabled":true}}`, want: []string{"mine *"}},
		"--settings, only":        {managed: only, flag: on, want: []string{"theirs *"}},
		"--settings adds nothing": {user: `{"sandbox":{"enabled":true}}`, flag: on},
	} {
		t.Run(name, func(t *testing.T) {
			limitsHome(t, c.user, c.project, c.managed)
			var flag []*Settings
			if c.flag != "" {
				raw, err := parseFlag(t, c.flag).TaskFlag()
				if err != nil {
					t.Fatal(err)
				}
				f, err := ParseTaskFlag(raw, false)
				if err != nil {
					t.Fatal(err)
				}
				flag = append(flag, f)
			}
			s, err := SandboxSetting(flag...)
			if err != nil || !s.On() || !slices.Equal(s.ExcludedCommands, c.want) {
				t.Errorf("%+v %v", s, err)
			}
		})
	}
	limitsHome(t, strings.Replace(on, `"enabled"`, `"allowManagedExcludedCommandsOnly":true,"enabled"`, 1), "", "")
	if got := Limits(true, nil); len(got) != 1 || !strings.Contains(got[0], "managed settings only") {
		t.Errorf("%q", got)
	}
	limitsHome(t, `{"sandbox":{"enabled":true}}`, "", "")
	if err := FlagProblem(parseFlag(t, on)); err == nil {
		t.Error("--settings lets a command out of the person's sandbox")
	}
}
