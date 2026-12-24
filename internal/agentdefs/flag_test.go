package agentdefs

import (
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
)

func TestParseJSON(t *testing.T) {
	t.Parallel()
	set := ParseJSON(`{
		"b":{"description":"Finds\n bugs","prompt":" Look. ","tools":["Read","Bash"],"disallowedTools":["Bash(git push *)","Write"],"permissionMode":"plan","model":"m","effort":"high","isolation":"worktree","background":true,"color":"red","experimental":{}},
		"a":{"description":"d","prompt":"","tools":"Bash, Read","initialPrompt":"x","hooks":{}}}`)
	if len(set.Problems) > 0 || len(set.Definitions) != 2 {
		t.Fatalf("%+v", set)
	}
	a, b := set.Definitions[0], set.Definitions[1]
	if a.Name != "a" || a.Prompt != "" || strings.Join(a.Tools, "|") != "bash|read" || strings.Join(a.Warnings, "|") != `the field "initialPrompt" has no effect|the field "hooks" has no effect here; --settings takes hooks for one conversation` {
		t.Errorf("%+v", a)
	}
	if b.Description != "Finds bugs" || b.Prompt != "Look." || strings.Join(b.Tools, "|") != "read|bash" || strings.Join(b.DisallowedTools, "|") != "bash(git push *)|write" ||
		b.PermissionMode != core.PermPlan || b.Model != "m" || b.Effort != "high" || b.Isolation != "worktree" || len(b.Warnings) > 0 || b.Scope != ScopeFlag || b.Path != FlagPath {
		t.Errorf("%+v", b)
	}
	for raw, want := range map[string]string{
		`{"a":`:                                  "invalid JSON",
		`[]`:                                     "expected an object",
		`null`:                                   "expected an object",
		`{"a":1}`:                                "expected an object",
		`{"-a":{"description":"d"}}`:             "must not start with '-'",
		`{"a b":{"description":"d"}}`:            "a name has letters",
		`{"a":{"prompt":"p"}}`:                   "description is required",
		`{"a":{"description":"d","tools":[]}}`:   "tools is empty",
		`{"a":{"description":"d","tools":null}}`: "tools must be a list or text",
		`{"a":{"description":"d","tools":["Bash",1]}}`:                "is not a tool name",
		`{"a":{"description":"d","disallowedTools":["Bash(a","b)"]}}`: "is not a tool name",
		`{"a":{"description":"d","disallowed_tools":["Bash"]}}`:       "did you mean disallowedTools?",
		`{"a":{"description":"d","permissionMode":"readonly"}}`:       "permissionMode",
		`{"a":{"description":"d","permissionMode":["plan"]}}`:         "permissionMode must be text",
		`{"a":{"description":"d"},"A":{"description":"d"}}`:           "given twice",
	} {
		if set := ParseJSON(raw); len(set.Problems) != 1 || !strings.Contains(set.Problems[0].Error, want) {
			t.Errorf("%s: %+v", raw, set)
		}
	}
}

func TestOver(t *testing.T) {
	t.Parallel()
	got := Set{Definitions: []Definition{{Name: "x", Path: "flag"}}, Problems: []Problem{{Name: "bad"}}}.Over(Set{
		Definitions: []Definition{{Name: "a"}, {Name: "Bad"}, {Name: "X", Path: "file"}}, Problems: []Problem{{Name: "x"}, {Path: "p"}}})
	if len(got.Definitions) != 2 || got.Definitions[0].Name != "a" || got.Definitions[1].Path != "flag" || len(got.Problems) != 2 {
		t.Errorf("%+v", got)
	}
}
