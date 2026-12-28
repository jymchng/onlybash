package mcp

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Card #483: what the OpenAI API refuses, and what it gets instead; an empty
// want is a schema that goes as it is.
func TestOpenAISchema(t *testing.T) {
	for _, c := range []struct{ in, want, note string }{
		{`{"type":"object","properties":{"$filter":{"type":"string"},"l":{"type":"array","items":{"type":"string"}},"items":{"default":{"type":"array"}}}}`, ``, ``},
		{`{}`, `{"type":"object","properties":{}}`, ``},
		{`{"type":"object"}`, `{"type":"object","properties":{}}`, ``},
		{`{"type":"object","properties":{"l":{"type":"array"},"o":{"type":"object","properties":{"m":{"type":["array","null"],"minItems":1}}},"e":{"anyOf":[{"type":"array"},{"type":"null"}]}}}`,
			`{"type":"object","properties":{"l":{"type":"array","items":{}},"o":{"type":"object","properties":{"m":{"type":["array","null"],"minItems":1,"items":{}}}},"e":{"anyOf":[{"type":"array","items":{}},{"type":"null"}]}}}`, ``},
		{`{"type":"object","properties":{"at":{"type":"array","items":[{"type":"number"},{"type":"array"}]}}}`,
			`{"type":"object","properties":{"at":{"type":"array","items":{"anyOf":[{"type":"number"},{"type":"array","items":{}}]}}}}`, ``},
		{`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"}},"oneOf":[{"required":["a"]},{"required":["b"]}]}`,
			`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"string"}}}`, `The arguments must fit exactly one of these groups: (1) "a"; (2) "b".`},
		{`{"type":"object","properties":{"a":{"type":"string"}},"not":{"required":["a","b"]},"enum":[{"a":"x"}]}`,
			`{"type":"object","properties":{"a":{"type":"string"}}}`, `The arguments must be one of these: [{"a":"x"}]. The arguments must not fit this JSON Schema: {"required":["a","b"]}.`},
	} {
		tool := schemaTool(t, c.in)
		got, note, err := tool.OpenAISchema()
		var want map[string]any
		if c.want != "" {
			want = schemaTool(t, c.want).InputSchema
		}
		if err != nil || note != c.note || !reflect.DeepEqual(got, want) {
			b, _ := json.Marshal(got)
			t.Errorf("%s\n%s\n%q %v", c.in, b, note, err)
		}
		if !reflect.DeepEqual(tool.InputSchema, schemaTool(t, c.in).InputSchema) {
			t.Errorf("%s: changed the server's schema", c.in)
		}
	}
	for in, want := range map[string]string{
		`{"type":"object","properties":{"a":{"type":"float"}}}`:                   `"properties.a.type" must be the name of a JSON type`,
		`{"type":"object","properties":{"a":{"type":"string"}},"required":false}`: `"required" must be a list of different names`,
		`{"type":"array","items":{}}`:                                             `of the type "array", not object`,
	} {
		if got, _, err := schemaTool(t, in).OpenAISchema(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
}

// The person reads which API does not get a tool.
func TestToolProblemsNameTheAPI(t *testing.T) {
	e := &Entry{}
	odd := schemaTool(t, `{"type":"object","properties":{"$filter":{"type":"string"}}}`)
	wrong := schemaTool(t, `{"type":"object","properties":{"a":{"type":"float"}}}`)
	got := strings.Join(toolProblems(e, []Tool{*odd, *wrong}), "\n")
	if strings.Count(got, "\n") != 1 || !strings.Contains(got, "models of the Anthropic API, unless it is loaded on demand: the property name") ||
		!strings.Contains(got, "models of the Anthropic API and the OpenAI API, unless") {
		t.Error(got)
	}
}
