package script

import (
	"reflect"
	"strings"
	"testing"
)

func TestReadMeta(t *testing.T) {
	good := map[string]Meta{
		"export const meta = {\n  name: 'audit-routes',\n  description: 'Audit every route',\n}\n\nreturn 1": {Name: "audit-routes", Description: "Audit every route"},
		"\ufeff// a comment with export const meta = {\n/* and\nanother */ export  const meta={\"name\":\"a\",description:`b\nc`,phases:[{title:'One',detail:'x'},'Two',],};": {
			Name: "a", Description: "b\nc", Phases: []Phase{{Title: "One", Detail: "x"}, {Title: "Two"}}},
		`export const meta = { name: 'a', description: 'it\'s \u00e9 \x41 \u{1F600} \ud83d\ude00', more: [1, -2.5, 0x10, 1_000, true, null, {a: {b: []}}] }`: {
			Name: "a", Description: "it's é A \U0001F600 \U0001F600"},
	}
	for src, want := range good {
		if got, err := ReadMeta(src); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s\n%+v, %v", src, got, err)
		}
	}
	bad := map[string]string{
		"":                         "begins with",
		"const meta = {}":          "begins with",
		"1; export const meta = 1": "begins with",
		"export const metadata = { name: 'a', description: 'b' }":                          "begins with",
		"export const meta = { name: NAME, description: 'b' }":                             "plain values",
		"export const meta = { ...x }":                                                     "plain values",
		"export const meta = { name: f(), description: 'b' }":                              "plain values",
		"export const meta = { name: `a${1}`, description: 'b' }":                          "plain values",
		"export const meta = { name: 'a' + 'b', description: 'b' }":                        "missing",
		"export const meta = { name: 'a' }":                                                "needs a name and a description",
		"export const meta = { name: '../a', description: 'b' }":                           "use letters",
		"export const meta = { name: 1, description: 'b' }":                                "must be a text",
		"export const meta = { name: 'a', description: 'b":                                 "does not end",
		"export const meta = { name: 'a',\n\n description: 'b\n' }":                        "line 3",
		"export const meta = { name: 'a', description: 'b', phases: 1 }":                   "must be a list",
		"export const meta = { name: 'a', description: 'b', x: 1e }":                       "not a number",
		"export const meta = " + strings.Repeat("[", 1000):                                 "too deeply",
		"export const meta = { name: '" + strings.Repeat("a", 65) + "', description: 'b'}": "longer than",
		strings.Repeat(" ", MaxScript+1):                                                   "longer than",
	}
	for src, want := range bad {
		if _, err := ReadMeta(src); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.80s: %v, want %q", src, err, want)
		}
	}
}

// FuzzReadMeta: a repository's file must not bring the daemon down.
func FuzzReadMeta(f *testing.F) {
	f.Add("export const meta = { name: 'a', description: '\\u{1F600}\\ud83d\\x4', phases: ['b'] } /* ")
	f.Fuzz(func(t *testing.T, src string) {
		if _, err := ReadMeta(src); err == nil {
			if _, err := Body(src); err != nil {
				t.Error(err)
			}
		}
	})
}
