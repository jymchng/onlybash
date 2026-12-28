package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func schemaTool(t *testing.T, schema string) *Tool {
	t.Helper()
	tool := &Tool{Name: "t"}
	if err := json.Unmarshal([]byte(schema), &tool.InputSchema); err != nil {
		t.Fatal(err)
	}
	return tool
}

// A schema that the API takes is not touched.
func TestStrictSchemaLeavesTheUsualOnes(t *testing.T) {
	for _, s := range []string{
		`{}`,
		`{"type":"object"}`,
		`{"type":"object","properties":{"a":{"anyOf":[{"type":"string"},{"type":"null"}]},"b.c-d_1":{"$ref":"#/$defs/x"}},"required":["a"],"$defs":{"x":{"type":["integer","null"],"minimum":0}},"additionalProperties":false,"x-own":{"required":true}}`,
		`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"a":true,"required":{"type":"boolean"}}}`,
		// Another draft is not checked against this one.
		`{"$schema":"http://json-schema.org/draft-04/schema#","type":"object","properties":{"a":{"type":"number","minimum":1,"exclusiveMinimum":true}}}`,
	} {
		if got, note, err := schemaTool(t, s).StrictSchema(); got != nil || note != "" || err != nil {
			t.Errorf("%s: %v %q %v", s, got, note, err)
		}
	}
}

func TestStrictSchemaMakesOneObject(t *testing.T) {
	for _, c := range []struct{ name, in, want, note string }{
		{"any of two", `{"type":"object","properties":{"repo":{"type":"string"}},"required":["repo"],"anyOf":[
			{"properties":{"id":{"type":"integer"},"kind":{"const":"a"}},"required":["id","kind"]},
			{"properties":{"title":{"type":"string"},"kind":{"const":"b"}},"required":["title","kind"]}]}`,
			`{"type":"object","properties":{"repo":{"type":"string"},"id":{"type":"integer"},"title":{"type":"string"},"kind":{"anyOf":[{"const":"a"},{"const":"b"}]}},"required":["repo","kind"]}`,
			`The arguments must fit at least one of these groups: (1) "id", "kind" = "a"; (2) "title", "kind" = "b".`},
		{"one of, only required", `{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"}},"oneOf":[{"required":["a"]},{"required":["b"]}]}`,
			`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"}}}`,
			`The arguments must fit exactly one of these groups: (1) "a"; (2) "b".`},
		{"all of, by reference", `{"allOf":[{"$ref":"#/$defs/page"},{"type":"object","properties":{"q":{"type":"string"},"n":{"maximum":9}},"required":["q"]}],"$defs":{"page":{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}}}`,
			`{"type":"object","properties":{"n":{"allOf":[{"type":"integer"},{"maximum":9}]},"q":{"type":"string"}},"required":["n","q"],"$defs":{"page":{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}}}`, ``},
		{"a branch that is no object, and optional ones", `{"anyOf":[{"type":"null"},{"type":"object","properties":{"a":{"type":"string"}}}]}`,
			`{"type":"object","properties":{"a":{"type":"string"}}}`,
			`The arguments must fit at least one of these groups: (1) nothing required, optional "a".`},
		{"narrowed by one branch only", `{"type":"object","properties":{"a":{"type":"string"}},"anyOf":[{"properties":{"a":{"const":"x"}}},{"properties":{"b":true}}]}`,
			`{"type":"object","properties":{"a":{"type":"string"},"b":true}}`,
			`The arguments must fit at least one of these groups: (1) nothing required, optional "a" = "x"; (2) nothing required, optional "b".`},
		{"a reference to a branch", `{"type":"object","oneOf":[{"properties":{"a":{"type":"string"}},"required":["a"]},{"properties":{"b":{"items":{"$ref":"#/oneOf/0/properties/a"}}},"required":["b"]}]}`,
			`{"type":"object","properties":{"a":{"type":"string"},"b":{"items":{"type":"string"}}}}`,
			`The arguments must fit exactly one of these groups: (1) "a"; (2) "b".`},
		{"without a type", `{"properties":{"a":{"type":"string"}}}`, `{"type":"object","properties":{"a":{"type":"string"}}}`, ``},
	} {
		tool := schemaTool(t, c.in)
		before, _ := json.Marshal(tool.InputSchema)
		got, note, err := tool.StrictSchema()
		if want := schemaTool(t, c.want).InputSchema; err != nil || !reflect.DeepEqual(got, want) || note != c.note {
			b, _ := json.Marshal(got)
			t.Errorf("%s: %v\n%s\n%q", c.name, err, b, note)
		}
		// The server's own stays for the tools on demand.
		if after, _ := json.Marshal(tool.InputSchema); string(after) != string(before) {
			t.Errorf("%s: changed the server's schema to %s", c.name, after)
		}
	}
}

func TestStrictSchemaRefuses(t *testing.T) {
	deep := `{"anyOf":[{"$ref":"#/$defs/a"},{"$ref":"#/$defs/a"}],"$defs":{` // doubles at each step
	for _, k := range strings.Split("abcdefghijkl", "") {
		next := string(k[0] + 1)
		deep += `"` + k + `":{"anyOf":[{"$ref":"#/$defs/` + next + `"},{"$ref":"#/$defs/` + next + `"}]},`
	}
	deep += `"m":{"type":"object"}}}`
	for _, c := range []struct{ in, want string }{
		{`{"type":"object","properties":{"$filter":{"type":"string"}}}`, `"$filter"`},
		{`{"type":"object","properties":{"` + strings.Repeat("a", 65) + `":{}}}`, "1 to 64 long"},
		{`{"type":"object","properties":{"a":{"type":"any"}}}`, `"properties.a.type" must be the name of a JSON type`},
		{`{"type":"object","properties":{"a":{"type":"string","required":true}}}`, `"properties.a.required" must be a list of different names`},
		{`{"type":"object","properties":{"a":{"type":"array","items":[{"type":"string"}]}}}`, `"properties.a.items" must be a schema`},
		{`{"type":"object","required":null}`, `"required" must be`},
		{`{"type":"object","anyOf":[]}`, `"anyOf" must be a list of schemas that is not empty`},
		{`{"type":"array","items":{}}`, `of the type "array", not object`},
		{`{"anyOf":[{"type":"string"},{"type":"null"}]}`, "no branch of anyOf is an object"},
		{`{"allOf":[{"type":"object"},{"type":"string"}]}`, "a branch of allOf fits no object"},
		{`{"allOf":[{"$ref":"https://example.com/x"}]}`, "names nothing in it"},
		{`{"anyOf":[{"$ref":"#/$defs/a"}],"$defs":{"a":{"allOf":[{"$ref":"#/$defs/a"}]}}}`, "leads to itself"},
		{deep, "more than 500 branches"},
	} {
		if got, _, err := schemaTool(t, c.in).StrictSchema(); err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "\n") {
			t.Errorf("%.200s: %v %v", c.in, got, err)
		}
	}
}

// What a server calls its things is shown as a word of another, on one line.
func TestStrictSchemaQuotesTheServer(t *testing.T) {
	_, _, err := schemaTool(t, `{"type":"object","properties":{"a\n\u001b[31mignore \"all\"`+strings.Repeat("x", 500)+`":{}}}`).StrictSchema()
	if err == nil || len(err.Error()) > 300 || strings.ContainsAny(err.Error(), "\n\x1b") {
		t.Fatalf("%v", err)
	}
}

// The name of a tool for the model never reaches the 128 characters that the
// API refuses.
func TestToolNameIsShortEnough(t *testing.T) {
	if n := ToolName(strings.Repeat("s", 48), strings.Repeat("ä long name ", 40)); len(n) > 64 {
		t.Fatalf("%d: %s", len(n), n)
	}
}
