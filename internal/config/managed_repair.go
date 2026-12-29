package config

import (
	"encoding/json"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/plugins"
)

// A value of the managed settings that cannot be read must not leave a
// restriction out, and nobody but the administrator can correct it. So it
// counts as the restrictive value, and is named, as on Claude Code's page
// "Keys that fail closed" (card #531). Keys that are not here stop the start
// when their value has the wrong type.

// repair is one such value.
type repair struct{ key, effect string }

const lockWord = "disable" // of the two keys that take a mode away

const quotedSwitch = "Take the quotes away: it counts as "

// managedSwitches are the keys at the top that restrict when they are true.
var managedSwitches = []string{"allowManagedHooksOnly", "allowManagedMcpServersOnly", "allowManagedPermissionRulesOnly",
	"disableBundledSkills", "disableSkillShellExecution", "disableWebUI", "disableWorkflows"}

// readable is the content of the settings file at path as it counts: that of
// the managed file with its unreadable values repaired.
func readable(path string, data []byte) ([]byte, []repair) {
	if path != ManagedSettingsPath() {
		return data, nil
	}
	var top object
	if json.Unmarshal(data, &top) != nil {
		return data, nil // the caller says what is wrong
	}
	r := &repairer{}
	for _, key := range managedSwitches {
		r.on(top, "", key)
	}
	r.lock(top, "", "disableAutoMode")
	top.each("disableAllHooks", func(k string, v json.RawMessage) {
		if _, ok := truth(v); !ok { // true would unload the managed hooks too
			delete(top, k)
			r.say("disableAllHooks", "It does not count, so hooks run")
		}
	})
	top.each("strictPluginOnlyCustomization", func(k string, v json.RawMessage) {
		if _, ok := truth(v); !ok && json.Unmarshal(v, new([]json.RawMessage)) != nil {
			top[k] = json.RawMessage("true")
			r.say("strictPluginOnlyCustomization", "It counts as true")
		}
	})
	const none = "It counts as an empty list, which allows nothing"
	repairList[json.RawMessage](r, top, "allowedMcpServers", none, true) // a bad entry matches nothing
	repairList[ChannelPlugin](r, top, "allowedChannelPlugins", none, true)
	repairList[plugins.SourceRule](r, top, "strictKnownMarketplaces", none, true)
	repairList[plugins.SourceRule](r, top, "allowedMarketplaces", none, true) // another name of it

	repairList[string](r, top, "allowedHttpHookUrls", none, true)
	repairList[string](r, top, "httpHookAllowedEnvVars", none, true)

	r.inside(top, "permissions", func(p object) {
		r.lock(p, "permissions.", "disableBypassPermissionsMode")
		r.lock(p, "permissions.", "disableAutoMode")
		r.on(p, "permissions.", "blockReadsOutsideWorkingDirectories")
		r.on(p, "permissions.", "blockWritesOutsideWorkingDirectories")
		r.on(p, "permissions.", "denyInsteadOfPrompting")
		p.each("defaultMode", func(k string, v json.RawMessage) {
			var mode string
			if json.Unmarshal(v, &mode) == nil {
				if m, ok := core.ParsePermissionMode(mode); ok && m != "" {
					return
				}
			}
			p[k] = json.RawMessage(`"default"`)
			r.say("permissions.defaultMode", "Conversations start in manual")
		})
		r.grants(p, "permissions.", []string{"deny", "ask"}, []string{"allow", "additionalDirectories"})
	})
	r.inside(top, "autoMode", func(a object) {
		r.on(a, "autoMode.", "classifyAllShell")
		r.grants(a, "autoMode.", []string{"soft_deny", "hard_deny"}, []string{"allow", "environment"})
	})
	if len(r.found) == 0 {
		return data, nil
	}
	fixed, err := json.Marshal(top)
	if err != nil {
		return data, nil
	}
	return fixed, r.found
}

type repairer struct{ found []repair }

func (r *repairer) say(key, effect string) { r.found = append(r.found, repair{key, effect}) }

// object is a JSON object. Its keys count in any case, as encoding/json
// matches them.
type object map[string]json.RawMessage

// each calls f with key as it is written in o, unless its value is null.
func (o object) each(key string, f func(k string, v json.RawMessage)) {
	for k, v := range o {
		if strings.EqualFold(k, key) && string(v) != "null" {
			f(k, v)
		}
	}
}

func truth(v json.RawMessage) (on, ok bool) {
	return string(v) == "true", string(v) == "true" || string(v) == "false"
}

// on repairs a switch that restricts when it is true.
func (r *repairer) on(o object, in, key string) {
	o.each(key, func(k string, v json.RawMessage) {
		if _, ok := truth(v); ok {
			return
		}
		switch string(v) {
		case `"true"`, `"false"`:
			o[k] = v[1 : len(v)-1]
			r.say(in+key, quotedSwitch+string(o[k]))
		default:
			o[k] = json.RawMessage("true")
			r.say(in+key, "It counts as true")
		}
	})
}

// lock repairs a key whose only value is "disable".
func (r *repairer) lock(o object, in, key string) {
	o.each(key, func(k string, v json.RawMessage) {
		if string(v) != `"`+lockWord+`"` {
			o[k] = json.RawMessage(`"` + lockWord + `"`)
			r.say(in+key, `It counts as "`+lockWord+`"`)
		}
	})
}

// inside repairs the object at key.
func (r *repairer) inside(top object, key string, f func(object)) {
	top.each(key, func(k string, v json.RawMessage) {
		var o object
		if json.Unmarshal(v, &o) != nil || o == nil {
			return
		}
		before := len(r.found)
		f(o)
		if len(r.found) == before {
			return
		}
		if fixed, err := json.Marshal(o); err == nil {
			top[k] = fixed
		}
	})
}

// grants repairs lists of text. What an object allows does not count while a
// list of what it forbids is incomplete.
func (r *repairer) grants(o object, in string, forbid, allow []string) {
	before := len(r.found)
	for _, key := range forbid {
		repairText(r, o, in, key, "What can be read of it counts; "+in+strings.Join(allow, " and "+in)+" do not count")
	}
	if len(r.found) > before {
		for _, key := range allow {
			o.each(key, func(k string, _ json.RawMessage) { delete(o, k) })
		}
		return
	}
	for _, key := range allow {
		repairText(r, o, in, key, "What can be read of it counts")
	}
}

func repairText(r *repairer, o object, in, key, effect string) {
	sub := &repairer{}
	repairList[string](sub, o, key, effect, false)
	for _, f := range sub.found {
		r.say(in+f.key, f.effect)
	}
}

// repairList takes the entries out that are no T; a value that is no list is
// an empty one, for which whole says what that means.
func repairList[T any](r *repairer, o object, key, whole string, allows bool) {
	o.each(key, func(k string, v json.RawMessage) {
		var all []json.RawMessage
		if json.Unmarshal(v, &all) != nil {
			o[k] = json.RawMessage("[]")
			r.say(key, whole)
			return
		}
		keep := []json.RawMessage{}
		for _, e := range all {
			if string(e) != "null" && json.Unmarshal(e, new(T)) == nil {
				keep = append(keep, e)
			}
		}
		if len(keep) == len(all) {
			return
		}
		o[k], _ = json.Marshal(keep)
		if allows {
			whole = "The entries that can be read count, and nothing else is allowed"
		}
		r.say(key, whole)
	})
}

// lockTo sets a key whose only value is "disable". Another word in a later
// file does not take it back.
func lockTo(p *string, v string) {
	if v == lockWord {
		*p = v
	}
}

// modeTo sets the mode that conversations start in. Who wrote a mode that
// does not exist wanted another than the usual one: that is manual, or the
// mode before when it is stricter.
func modeTo(p *string, v string) {
	if v == "" {
		return
	}
	if _, ok := core.ParsePermissionMode(v); ok {
		*p = v
		return
	}
	before, ok := core.ParsePermissionMode(*p)
	if !ok || before == "" {
		before = core.PermManual
	}
	*p = string(core.NarrowPermissionMode(before, core.PermManual))
}
