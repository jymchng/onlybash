package mcp

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// The input schema of a tool, as a server wrote it and as the Anthropic API
// takes it. That API refuses the whole request for one schema it does not
// like: with anyOf, oneOf or allOf at its root, with a property name of other
// characters than its own, or one that is no JSON Schema.

const (
	draft2020     = "https://json-schema.org/draft/2020-12/schema"
	maxBranches   = 500  // of one schema that is made flat, with those in them
	maxGroupsText = 2000 // bytes of the sentence that names the groups
)

var propertyRE = lazyregexp.New(`^[A-Za-z0-9_.-]{1,64}$`)

// StrictSchema is the tool's input schema for the Anthropic API: nil if that
// takes the server's own, else one object with the properties of all branches,
// and note, a sentence for the description on which of them belong together.
// An error says, in one line, why there is none.
func (t *Tool) StrictSchema() (schema map[string]any, note string, err error) {
	if len(t.InputSchema) == 0 {
		return nil, "", nil
	}
	schema, note, err = oneObject(t.InputSchema)
	if err != nil {
		return nil, "", err
	}
	s := schema
	if s == nil {
		s = t.InputSchema
	}
	props, _ := s["properties"].(map[string]any)
	for _, name := range sortedNames(props) {
		if !propertyRE.MatchString(name) {
			return nil, "", errs.Errorf("the property name %s has other characters than A-Z a-z 0-9 _ . - or is not 1 to 64 long", inQuotes(name))
		}
	}
	return schema, note, nil
}

// oneObject is s as one object without combinators at its root, nil if it is
// one, and the sentence on which properties belong together.
func oneObject(s map[string]any) (schema map[string]any, note string, err error) {
	if dialect, ok := s["$schema"].(string); !ok || strings.TrimSuffix(dialect, "#") == draft2020 {
		if err := checkMeta(s, "", nil); err != nil {
			return nil, "", errs.Errorf("its input schema is not valid: %w", err)
		}
	}
	flat, changed := s, false
	if s["anyOf"] != nil || s["oneOf"] != nil || s["allOf"] != nil {
		f := flattener{root: s}
		one, problem := f.object(s, nil)
		if problem == nil {
			one, problem = f.whole(one)
		}
		if problem != nil {
			return nil, "", errs.Errorf("its input schema cannot be made into one object: %w", problem)
		}
		flat, note, changed = one, strings.Join(f.notes, " "), true
	}
	switch kind := flat["type"].(type) {
	case string:
		if kind != "object" {
			return nil, "", errs.Errorf("its input schema is of the type %s, not object", inQuotes(kind))
		}
	case nil:
		flat, changed = with(flat, "type", "object"), true
	default:
		if !mayBeObject(flat) {
			return nil, "", errs.Errorf("its input schema is not of the type object")
		}
		flat, changed = with(flat, "type", "object"), true
	}
	if _, ok := flat["properties"].(map[string]any); !ok && flat["properties"] != nil {
		return nil, "", errs.Errorf("the properties of its input schema are not an object")
	}
	if !changed {
		return nil, "", nil
	}
	return flat, note, nil
}

// inQuotes is a server's word in a sentence of this program.
func inQuotes(s string) string {
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80]) + "…"
	}
	return fmt.Sprintf("%q", oneLine(s))
}

func sortedNames(m map[string]any) []string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

// with is a copy of m with one more key.
func with(m map[string]any, key string, v any) map[string]any {
	out := make(map[string]any, len(m)+1)
	for k, old := range m {
		out[k] = old
	}
	out[key] = v
	return out
}

// mayBeObject reports whether a schema's type allows an object.
func mayBeObject(s map[string]any) bool {
	switch kind := s["type"].(type) {
	case nil:
		return true
	case string:
		return kind == "object"
	case []any:
		return slices.Contains(kind, any("object"))
	}
	return false
}

// ---- one object from the branches ----

type flattener struct {
	root  map[string]any
	seen  int
	notes []string
}

// object is s without combinators and references at its root. within are the
// references that led to it.
func (f *flattener) object(s map[string]any, within []string) (map[string]any, error) {
	if f.seen++; f.seen > maxBranches {
		return nil, errs.Errorf("it has more than %d branches", maxBranches)
	}
	out := map[string]any{}
	for k, v := range s {
		switch k {
		case "anyOf", "oneOf", "allOf":
		case "$ref":
			if len(within) == 0 {
				out[k] = v // of the root itself: the API takes it
			}
		default:
			out[k] = v
		}
	}
	props := map[string]any{}
	if own, ok := s["properties"].(map[string]any); ok {
		for k, v := range own {
			props[k] = v
		}
	}
	required := names(s["required"])
	if ref, ok := s["$ref"].(string); ok && len(within) > 0 {
		target, next, err := f.follow(ref, within)
		if err != nil {
			return nil, err
		}
		if target, err = f.object(target, next); err != nil {
			return nil, err
		}
		merge(props, target)
		required = union(required, names(target["required"]))
		if out["type"] == nil && target["type"] != nil {
			out["type"] = target["type"]
		}
	}
	for _, word := range []string{"allOf", "anyOf", "oneOf"} {
		if s[word] == nil {
			continue
		}
		branches, err := f.branches(s[word], word, within)
		if err != nil {
			return nil, err
		}
		if word == "allOf" {
			for _, b := range branches {
				merge(props, b)
				required = union(required, names(b["required"]))
			}
			continue
		}
		var every []string
		for i, b := range branches {
			if r := names(b["required"]); i == 0 {
				every = r
			} else {
				every = slices.DeleteFunc(slices.Clone(every), func(n string) bool { return !slices.Contains(r, n) })
			}
		}
		either(props, branches)
		required = union(required, every)
		if len(within) == 0 {
			f.notes = append(f.notes, groups(word, branches))
		}
	}
	if s["properties"] != nil || len(props) > 0 {
		out["properties"] = props
	}
	delete(out, "required")
	if len(required) > 0 {
		list := make([]any, len(required))
		for i, n := range required {
			list[i] = n
		}
		out["required"] = list
	}
	return out, nil
}

// branches are those of a combinator that an object can fit, each made flat.
func (f *flattener) branches(v any, word string, within []string) (out []map[string]any, _ error) {
	list, ok := v.([]any)
	if !ok {
		return nil, errs.Errorf("%s is not a list", word)
	}
	for _, v := range list {
		b, isMap := v.(map[string]any)
		one, err := f.object(b, append(slices.Clone(within), ""))
		if err != nil {
			return nil, err
		}
		if (isMap || v == true) && mayBeObject(one) {
			out = append(out, one)
		} else if word == "allOf" {
			return nil, errs.Errorf("a branch of allOf fits no object")
		}
	}
	if len(out) == 0 {
		return nil, errs.Errorf("no branch of %s is an object", word)
	}
	return out, nil
}

// follow is what a reference within the schema names.
func (f *flattener) follow(ref string, within []string) (map[string]any, []string, error) {
	if slices.Contains(within, ref) {
		return nil, nil, errs.Errorf("the reference %s leads to itself", inQuotes(ref))
	}
	target, ok := resolve(f.root, ref).(map[string]any)
	if !ok {
		return nil, nil, errs.Errorf("the reference %s names nothing in it", inQuotes(ref))
	}
	return target, append(slices.Clone(within), ref), nil
}

// resolve is what a JSON pointer such as "#/$defs/user" names, nil if nothing.
func resolve(root map[string]any, ref string) any {
	path, ok := strings.CutPrefix(ref, "#")
	if !ok {
		return nil
	}
	var at any = root
	if path == "" {
		return at
	}
	if path, ok = strings.CutPrefix(path, "/"); !ok {
		return nil
	}
	for _, step := range strings.Split(path, "/") {
		step = strings.NewReplacer("~1", "/", "~0", "~").Replace(step)
		switch v := at.(type) {
		case map[string]any:
			at = v[step]
		case []any:
			at = nil
			for i := range v {
				if fmt.Sprint(i) == step {
					at = v[i]
				}
			}
		default:
			return nil
		}
	}
	return at
}

// whole is flat with what its references to branches name in their place, as
// flat has none of these any more. It is an error if another reference leads
// to a place that only the server's schema had.
func (f *flattener) whole(flat map[string]any) (map[string]any, error) {
	v, err := f.inline(flat, nil)
	if err != nil {
		return nil, err
	}
	flat, _ = v.(map[string]any)
	return flat, checkMeta(flat, "", func(s map[string]any) error {
		ref, _ := s["$ref"].(string)
		if strings.HasPrefix(ref, "#/") && resolve(f.root, ref) != nil && resolve(flat, ref) == nil {
			return errs.Errorf("the reference %s leads to a part that changed", inQuotes(ref))
		}
		return nil
	})
}

func (f *flattener) inline(v any, within []string) (any, error) {
	switch v := v.(type) {
	case map[string]any:
		ref, _ := v["$ref"].(string)
		if strings.HasPrefix(ref, "#/anyOf/") || strings.HasPrefix(ref, "#/oneOf/") || strings.HasPrefix(ref, "#/allOf/") {
			if f.seen++; f.seen > maxBranches {
				return nil, errs.Errorf("it has more than %d branches and references to them", maxBranches)
			}
			target, next, err := f.follow(ref, within)
			if err != nil {
				return nil, err
			}
			return f.inline(target, next)
		}
		out := make(map[string]any, len(v))
		for k, sub := range v {
			one, err := f.inline(sub, within)
			if err != nil {
				return nil, err
			}
			out[k] = one
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, sub := range v {
			one, err := f.inline(sub, within)
			if err != nil {
				return nil, err
			}
			out[i] = one
		}
		return out, nil
	}
	return v, nil
}

// merge adds the properties of a branch to props; one that both have must fit
// both.
func merge(props, branch map[string]any) {
	more, _ := branch["properties"].(map[string]any)
	for k, v := range more {
		if old, ok := props[k]; ok && !reflect.DeepEqual(old, v) {
			v = map[string]any{"allOf": []any{old, v}}
		}
		props[k] = v
	}
}

// either adds the properties of branches of which one is enough. A property
// that the object itself has is narrowed only when every branch narrows it.
func either(props map[string]any, branches []map[string]any) {
	var order []string
	forms := map[string][]any{}
	in := map[string]int{}
	for _, b := range branches {
		more, _ := b["properties"].(map[string]any)
		for _, k := range sortedNames(more) {
			if in[k]++; in[k] == 1 {
				order = append(order, k)
			}
			if !slices.ContainsFunc(forms[k], func(v any) bool { return reflect.DeepEqual(v, more[k]) }) {
				forms[k] = append(forms[k], more[k])
			}
		}
	}
	for _, k := range order {
		v := forms[k][0]
		if len(forms[k]) > 1 {
			v = map[string]any{"anyOf": forms[k]}
		}
		if own, ok := props[k]; !ok {
			props[k] = v
		} else if in[k] == len(branches) && !reflect.DeepEqual(own, v) {
			props[k] = map[string]any{"allOf": []any{own, v}}
		}
	}
}

// names are the texts of a list.
func names(v any) (out []string) {
	list, _ := v.([]any)
	for _, n := range list {
		if n, ok := n.(string); ok {
			out = append(out, n)
		}
	}
	return out
}

func union(a, b []string) []string {
	for _, n := range b {
		if !slices.Contains(a, n) {
			a = append(slices.Clip(a), n)
		}
	}
	return a
}

// groups is the sentence on which parameters belong together.
func groups(word string, branches []map[string]any) string {
	text := "The arguments must fit at least one of these groups:"
	if word == "oneOf" {
		text = "The arguments must fit exactly one of these groups:"
	}
	for i, b := range branches {
		props, _ := b["properties"].(map[string]any)
		required := names(b["required"])
		var words []string
		for _, n := range required {
			p, _ := props[n].(map[string]any)
			words = append(words, inQuotes(n)+fixed(p))
		}
		group := strings.Join(words, ", ")
		if group == "" {
			group = "nothing required"
		}
		var free []string
		for _, n := range sortedNames(props) {
			if p, _ := props[n].(map[string]any); !slices.Contains(required, n) {
				free = append(free, inQuotes(n)+fixed(p))
			}
		}
		if len(free) > 0 {
			group += ", optional " + strings.Join(free, ", ")
		}
		group = fmt.Sprintf(" (%d) %s", i+1, group)
		if len(text)+len(group) > maxGroupsText {
			text += " and others"
			break
		}
		if i > 0 {
			text += ";"
		}
		text += group
	}
	return text + "."
}

// fixed is the only value that a property of a group can have, if it has one.
func fixed(p map[string]any) string {
	v, ok := p["const"]
	if list, _ := p["enum"].([]any); !ok && len(list) == 1 {
		v, ok = list[0], true
	}
	if s, isText := v.(string); isText {
		return " = " + inQuotes(s)
	}
	switch v.(type) {
	case bool, float64:
		return fmt.Sprintf(" = %v", v)
	}
	return ""
}

// ---- the meta-schema of draft 2020-12 ----

// What the value of a keyword must be. Every other keyword may be anything.
var metaKinds = map[string]string{
	"$id": "text", "$schema": "text", "$ref": "text", "$anchor": "text", "$dynamicRef": "text", "$dynamicAnchor": "text", "$comment": "text",
	"$recursiveRef": "text", "$recursiveAnchor": "text", "$vocabulary": "object", "$defs": "schemas", "definitions": "schemas",
	"prefixItems": "list", "items": "schema", "contains": "schema", "additionalProperties": "schema", "properties": "schemas", "patternProperties": "schemas",
	"dependentSchemas": "schemas", "propertyNames": "schema", "if": "schema", "then": "schema", "else": "schema", "allOf": "list", "anyOf": "list", "oneOf": "list",
	"not": "schema", "unevaluatedItems": "schema", "unevaluatedProperties": "schema",
	"type": "type", "enum": "values", "multipleOf": "positive", "maximum": "number", "exclusiveMaximum": "number", "minimum": "number", "exclusiveMinimum": "number",
	"maxLength": "count", "minLength": "count", "maxItems": "count", "minItems": "count", "maxContains": "count", "minContains": "count",
	"maxProperties": "count", "minProperties": "count", "pattern": "text", "uniqueItems": "switch", "required": "names", "dependentRequired": "namelists",
	"dependencies": "mixed", "title": "text", "description": "text", "deprecated": "switch", "readOnly": "switch", "writeOnly": "switch", "examples": "values",
	"format": "text", "contentEncoding": "text", "contentMediaType": "text", "contentSchema": "schema",
}

var metaWords = map[string]string{
	"text": "a text", "object": "an object", "schemas": "an object of schemas", "list": "a list of schemas that is not empty", "schema": "a schema",
	"type": "the name of a JSON type, or a list of them", "values": "a list", "positive": "a number above 0", "number": "a number", "count": "a whole number from 0 on",
	"switch": "true or false", "names": "a list of different names", "namelists": "an object of lists of names", "mixed": "an object of schemas and lists of names",
}

var jsonTypes = []string{"array", "boolean", "integer", "null", "number", "object", "string"}

// checkMeta says what in v is no JSON Schema; at is where v is. visit, if
// any, sees every schema in it.
func checkMeta(v any, at string, visit func(map[string]any) error) error {
	if _, ok := v.(bool); ok {
		return nil
	}
	s, ok := v.(map[string]any)
	if !ok {
		return errs.Errorf("%s must be a schema", inQuotes(at))
	}
	if visit != nil {
		if err := visit(s); err != nil {
			return err
		}
	}
	for _, k := range sortedNames(s) {
		kind := metaKinds[k]
		if kind == "" {
			continue
		}
		here := strings.TrimPrefix(at+"."+k, ".")
		// With a visitor the schema was checked before, or is of another draft.
		if visit == nil && !fitsKind(kind, s[k]) {
			return errs.Errorf("%s must be %s", inQuotes(here), metaWords[kind])
		}
		switch kind {
		case "schema":
			if err := within(s[k], here, visit); err != nil {
				return err
			}
		case "list":
			list, _ := s[k].([]any)
			for i, sub := range list {
				if err := within(sub, fmt.Sprintf("%s.%d", here, i), visit); err != nil {
					return err
				}
			}
		case "schemas", "mixed":
			m, _ := s[k].(map[string]any)
			for _, name := range sortedNames(m) {
				if _, isList := m[name].([]any); isList && kind == "mixed" {
					continue
				}
				if err := within(m[name], here+"."+name, visit); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// within is checkMeta for a part of a schema.
func within(v any, at string, visit func(map[string]any) error) error {
	if _, ok := v.(map[string]any); !ok && visit != nil {
		return nil
	}
	return checkMeta(v, at, visit)
}

func fitsKind(kind string, v any) bool {
	switch kind {
	case "text":
		_, ok := v.(string)
		return ok
	case "switch":
		_, ok := v.(bool)
		return ok
	case "object", "schemas":
		_, ok := v.(map[string]any)
		return ok
	case "schema":
		_, isMap := v.(map[string]any)
		_, isBool := v.(bool)
		return isMap || isBool
	case "list":
		list, ok := v.([]any)
		return ok && len(list) > 0
	case "values":
		_, ok := v.([]any)
		return ok
	case "number", "positive", "count":
		n, ok := v.(float64)
		return ok && (kind == "number" || kind == "positive" && n > 0 || kind == "count" && n >= 0 && n == math.Trunc(n))
	case "names":
		return differentNames(v)
	case "namelists", "mixed":
		m, ok := v.(map[string]any)
		for _, one := range m {
			_, isList := one.([]any)
			ok = ok && (differentNames(one) || kind == "mixed" && !isList)
		}
		return ok
	case "type":
		if one, ok := v.(string); ok {
			return slices.Contains(jsonTypes, one)
		}
		list, _ := v.([]any)
		return len(list) > 0 && differentNames(v) && !slices.ContainsFunc(names(v), func(n string) bool { return !slices.Contains(jsonTypes, n) })
	}
	return true
}

func differentNames(v any) bool {
	list, ok := v.([]any)
	seen := map[string]bool{}
	for _, n := range list {
		n, isText := n.(string)
		if !isText || seen[n] {
			return false
		}
		seen[n] = true
	}
	return ok
}

// ---- tools that are left out ----

// readTool reads one entry of tools/list. A tool that cannot be read is
// nothing against the others: problem says why it is left out.
func readTool(raw json.RawMessage) (t Tool, problem string) {
	err := json.Unmarshal(raw, &t)
	if t.Name == "" {
		return t, "a tool without a name"
	}
	if err != nil { // the other fields are read all the same
		problem = toolProblem(&t, "its entry in the list of tools is not as MCP wants it")
		var parts struct {
			InputSchema json.RawMessage `json:"inputSchema"`
		}
		if json.Unmarshal(raw, &parts) == nil && !strings.HasPrefix(strings.TrimSpace(string(parts.InputSchema)), "{") {
			problem = toolProblem(&t, "its input schema is not an object")
		}
	}
	return t, problem
}

func toolProblem(t *Tool, why string) string {
	return oneLine(t.Name) + ": " + why
}

// toolProblems are those of the tools that an API would refuse, for the
// person. One that is loaded on demand does not go to it.
func toolProblems(e *Entry, tools []Tool) (out []string) {
	for i := range tools {
		loading := e.loading(&tools[i])
		if loading == LoadOnDemand {
			continue
		}
		_, _, err := tools[i].StrictSchema()
		_, _, openAI := tools[i].OpenAISchema()
		of := "the Anthropic API"
		switch {
		case err == nil && openAI == nil:
			continue
		case err == nil:
			of, err = "the OpenAI API", openAI
		case openAI != nil:
			of = "the Anthropic API and the OpenAI API"
		}
		where := "not offered to models of " + of
		if loading != LoadEager {
			where += ", unless it is loaded on demand"
		}
		out = append(out, toolProblem(&tools[i], where+": "+err.Error()))
	}
	return out
}
