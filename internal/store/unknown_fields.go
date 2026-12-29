package store

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/jymchng/onlybash/internal/core"
)

// Somebody who goes back one version opens a state file with fields that the
// older version does not know, and saves it. What a newer version wrote is kept
// then, and is there again when it comes back (card #501): in the records
// themselves, in the objects in them, and lists of records of a new kind. Not
// in the elements of a list inside a record.
//
// So a new field can stand beside values that an older version changed since. One
// that lets an agent do more must name what it belongs to, and count for nothing
// when that is no longer so, as Session.PermissionModeAt does.

// unknownField is a field this version does not know, or a known object with
// such fields in it.
type unknownField struct {
	raw json.RawMessage
	in  unknownFields
}

type unknownFields map[string]unknownField

// unknownRecords is what a state file, or a line of its journal, has that this
// version does not know.
type unknownRecords struct {
	of    map[encKey]unknownFields
	lists map[string]json.RawMessage
}

var recordTypes = map[string]reflect.Type{
	"agents": reflect.TypeFor[core.Agent](), "sessions": reflect.TypeFor[core.Session](), "tasks": reflect.TypeFor[core.Task](),
	"artifacts": reflect.TypeFor[core.Artifact](), "checkpoints": reflect.TypeFor[core.Checkpoint](),
	"workflow_runs": reflect.TypeFor[core.WorkflowRun](), "schedules": reflect.TypeFor[core.Schedule](),
}

// fieldsOf are the fields of a struct by the name they have in JSON, nil for a
// type that is no struct or reads its own JSON.
func fieldsOf(t reflect.Type) map[string]reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || reflect.PointerTo(t).Implements(reflect.TypeFor[json.Unmarshaler]()) {
		return nil
	}
	out := map[string]reflect.Type{}
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		switch {
		case f.Tag.Get("json") == "-":
		case f.Anonymous && name == "":
			for k, v := range fieldsOf(f.Type) {
				out[k] = v
			}
		case !f.IsExported():
		case name == "":
			out[strings.ToLower(f.Name)] = f.Type
		default:
			out[strings.ToLower(name)] = f.Type
		}
	}
	return out
}

// knownFields is a mark for all fields that this version knows. A file with the
// same mark has no others.
var knownFields = sync.OnceValue(func() string {
	h := fnv.New64a()
	var add func(path string, t reflect.Type, above []reflect.Type)
	add = func(path string, t reflect.Type, above []reflect.Type) {
		for _, a := range above {
			if a == t {
				return
			}
		}
		fields := fieldsOf(t)
		for _, name := range sortedKeys(fields) {
			_, _ = io.WriteString(h, path+"."+name+"\n")
			add(path+"."+name, fields[name], append(above, t))
		}
	}
	for _, kind := range sortedKeys(recordTypes) {
		add(kind, recordTypes[kind], nil)
	}
	add("", reflect.TypeFor[memorySnapshot](), nil)
	return fmt.Sprintf("%016x", h.Sum64())
})

func unknownIn(raw []byte, t reflect.Type) unknownFields {
	known := fieldsOf(t)
	if known == nil {
		return nil
	}
	var has map[string]json.RawMessage
	if json.Unmarshal(raw, &has) != nil {
		return nil
	}
	var out unknownFields
	for name, v := range has {
		u := unknownField{}
		if ft, ok := known[strings.ToLower(name)]; !ok {
			u.raw = v
		} else if u.in = unknownIn(v, ft); u.in == nil {
			continue
		}
		if out == nil {
			out = unknownFields{}
		}
		out[name] = u
	}
	return out
}

// into puts the fields back into the JSON of a record.
func (u unknownFields) into(raw json.RawMessage) (json.RawMessage, error) {
	if len(u) == 0 {
		return raw, nil
	}
	var has map[string]json.RawMessage
	if err := json.Unmarshal(raw, &has); err != nil || has == nil {
		return raw, err
	}
	for name, f := range u {
		now, there := has[name]
		switch {
		case f.in == nil && !there:
			has[name] = f.raw
		case f.in != nil && there: // else the object is gone, and they with it
			with, err := f.in.into(now)
			if err != nil {
				return nil, err
			}
			has[name] = with
		}
	}
	return json.Marshal(has)
}

func (u *unknownRecords) any() bool { return u != nil && len(u.of)+len(u.lists) > 0 }

func (u *unknownRecords) into(key encKey, raw json.RawMessage) (json.RawMessage, error) {
	if u == nil {
		return raw, nil
	}
	return u.of[key].into(raw)
}

// mark is the "fields" of a file. A plus says that it has more than those.
func (u *unknownRecords) mark() string {
	if u.any() {
		return knownFields() + "+"
	}
	return knownFields()
}

// ids are the keys of the records of one kind, in their order.
func (s *memorySnapshot) ids(kind string) []encKey {
	var out []encKey
	add := func(k byte, id string) { out = append(out, encKey{k, id}) }
	switch kind {
	case "agents":
		for _, r := range s.Agents {
			add('a', r.ID)
		}
	case "sessions":
		for _, r := range s.Sessions {
			add('s', r.ID)
		}
	case "tasks":
		for _, r := range s.Tasks {
			add('t', r.ID)
		}
	case "artifacts":
		for _, r := range s.Artifacts {
			add('f', r.ID)
		}
	case "checkpoints":
		for _, r := range s.Checkpoints {
			add('c', r.ID)
		}
	case "workflow_runs":
		for _, r := range s.WorkflowRuns {
			add('w', r.ID)
		}
	case "schedules":
		for _, r := range s.Schedules {
			add('h', r.ID)
		}
	}
	return out
}

// findUnknown reads data, from which s was decoded, once more. fields is the
// mark of who wrote it, "" for a version without this, which knew no more
// fields than this one.
func (s *memorySnapshot) findUnknown(data []byte, fields string) {
	if fields == "" || fields == knownFields() {
		return
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(data, &top) != nil {
		return
	}
	known := fieldsOf(reflect.TypeFor[journalLine]())
	u := &unknownRecords{of: map[encKey]unknownFields{}, lists: map[string]json.RawMessage{}}
	for name, raw := range top {
		if known[strings.ToLower(name)] == nil {
			u.lists[name] = raw
			continue
		}
		t := recordTypes[name]
		var list []json.RawMessage
		if t == nil || json.Unmarshal(raw, &list) != nil {
			continue
		}
		for i, key := range s.ids(name) {
			if i < len(list) {
				u.of[key] = unknownIn(list[i], t) // nil too: a journal's line replaces the record
			}
		}
	}
	s.unknown = u
}

// replayUnknown takes over what a line of the journal replaced.
func (s *memorySnapshot) replayUnknown(l *journalLine) {
	if l.unknown == nil {
		return
	}
	if s.unknown == nil {
		s.unknown = &unknownRecords{of: map[encKey]unknownFields{}, lists: map[string]json.RawMessage{}}
	}
	for key, f := range l.unknown.of {
		s.unknown.of[key] = f
	}
	for name, raw := range l.unknown.lists {
		s.unknown.lists[name] = raw
	}
}

// tidy drops the entries of records without unknown fields.
func (u *unknownRecords) tidy() *unknownRecords {
	if u == nil {
		return nil
	}
	for key, f := range u.of {
		if len(f) == 0 {
			delete(u.of, key)
		}
	}
	if !u.any() {
		return nil
	}
	return u
}

// encode is the state file of s.
func (s *memorySnapshot) encode() ([]byte, error) {
	s.Fields = s.unknown.mark()
	data, err := json.Marshal(s)
	if err != nil || !s.unknown.any() {
		return data, err
	}
	var raw rawSnapshot
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	for name, list := range map[string][]json.RawMessage{"agents": raw.Agents, "sessions": raw.Sessions, "tasks": raw.Tasks, "artifacts": raw.Artifacts,
		"checkpoints": raw.Checkpoints, "workflow_runs": raw.WorkflowRuns, "schedules": raw.Schedules} {
		for i, key := range s.ids(name) {
			if list[i], err = s.unknown.into(key, list[i]); err != nil {
				return nil, err
			}
		}
	}
	if data, err = json.Marshal(raw); err != nil {
		return nil, err
	}
	return append(s.unknown.appendLists(data[:len(data)-1]), '}'), nil
}

func (u *unknownRecords) appendLists(b []byte) []byte {
	if u == nil {
		return b
	}
	for _, name := range sortedKeys(u.lists) {
		quoted, _ := json.Marshal(name)
		b = append(append(append(append(b, ','), quoted...), ':'), u.lists[name]...)
	}
	return b
}

func sortedKeys[V any](m map[string]V) []string {
	return slices.Sorted(maps.Keys(m))
}
