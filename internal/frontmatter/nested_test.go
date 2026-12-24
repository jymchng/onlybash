package frontmatter

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestNested(t *testing.T) {
	for name, c := range map[string]struct{ yaml, want string }{
		"as in the documentation": {`hooks:
  PreToolUse:
    - matcher: "Bash"
      hooks:
        - type: command
          command: '"${CLAUDE_PROJECT_DIR}"/scripts/security-check.sh'
`, `{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"\"${CLAUDE_PROJECT_DIR}\"/scripts/security-check.sh"}]}]}`},
		"lists that are not indented, comments, types": {`hooks:
  # a guard
  Stop:   # at the end
  - hooks:
    - type: command
      command: echo it's "done" # not this
      timeout: 5
      once: true

      args: [a, "b, c", 'it''s', {x: 1.5, "y z": null}, ]
  PostToolUse: []
name: x`, `{"Stop":[{"hooks":[{"type":"command","command":"echo it's \"done\"","timeout":5,"once":true,"args":["a","b, c","it's",{"x":1.5,"y z":null}]}]}],"PostToolUse":[]}`},
		"block text": {`hooks:
  a: |
    one
      two # kept

    three
  b: >-
    one
    two

    three
  c:
    - |
      x
    - y
  "d e": "a\tb\u00e9\x41\"\\"
  f: plain text
    goes on`, `{"a":"one\n  two # kept\n\nthree\n","b":"one two\nthree","c":["x\n","y"],"d e":"a\tbéA\"\\","f":"plain text goes on"}`},
		"inline":  {`hooks: {Stop: [{hooks: [{type: command, command: "a: b, c"}]}]}`, `{"Stop":[{"hooks":[{"type":"command","command":"a: b, c"}]}]}`},
		"nothing": {"hooks:\nname: x", `null`},
		"lists in lists": {`hooks:
  - - a
    - b
  -
    c: d
    e: 2x`, `[["a","b"],{"c":"d","e":"2x"}]`},
	} {
		got, err := Nested("---\nname: a\n"+c.yaml+"\n---\nhooks: no\n", "hooks")
		var g, w any
		if err != nil || json.Unmarshal(got, &g) != nil || json.Unmarshal([]byte(c.want), &w) != nil || !reflect.DeepEqual(g, w) {
			t.Errorf("%s: %v\n got %s\nwant %s", name, err, got, c.want)
		}
	}
	for _, doc := range []string{"no header", "---\nname: x\n---\nhooks: y", "---\nmeta:\n  hooks: y\n---\n"} {
		if got, err := Nested(doc, "hooks"); got != nil || err != nil {
			t.Errorf("%q: %s, %v", doc, got, err)
		}
	}
	for yaml, want := range map[string]string{
		"hooks:\n  a: &x 1":                  "line 3: ",
		"hooks:\n  a: *x":                    "needs quotes",
		"hooks:\n  a: !!str 1":               "needs quotes",
		"hooks:\n  a: 1\n  a: 2":             "line 4: a is given twice",
		"hooks:\n  a: 1\nhooks:\n  b: 2":     "hooks is given twice",
		"hooks:\n  a: 1\n    b: 2":           "",
		"hooks:\n  a:\n      b: 1\n    c: 2": "wrong indentation",
		"hooks:\n\ta: 1":                     "a tab",
		"hooks:\n  a: \"x":                   "not closed",
		"hooks:\n  a: \"x\" y":               "cannot read",
		"hooks:\n  a: \"\\q\"":               "cannot read",
		"hooks:\n  a: [x, y":                 "not closed",
		"hooks:\n  a: {x: 1, x: 2}":          "given twice",
		"hooks:\n  a: b: c":                  "needs quotes",
		"hooks:\n  word":                     "is not",
		"hooks: " + strings.Repeat("[", 40):  "too deep",
		"hooks:\n  a: |2\n    x":             "cannot read",
	} {
		if got, err := Nested("---\n"+yaml+"\n---\n", "hooks"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %s, %v", yaml, got, err)
		}
	}
}

func FuzzNested(f *testing.F) {
	f.Add("hooks:\n  a:\n  - b: \"c\"\n    d: [e, {f: g}]\n")
	f.Fuzz(func(t *testing.T, yaml string) {
		if got, err := Nested("---\n"+yaml+"\n---\n", "hooks"); err == nil && got != nil && !json.Valid(got) {
			t.Errorf("%q", got)
		}
	})
}
