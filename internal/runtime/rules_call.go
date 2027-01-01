package runtime

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/workflow/script"
)

// Deny and ask rules about a call as a whole, checked before the tool runs
// (permissions.go checks what a command, a file or an address is):
//
//	Skill(deploy)  Skill(deploy *)   one skill; the name alone finds a
//	                                 plugin's skill too
//	Skill(mcp__docs__*)              every skill of an MCP server
//	Agent(Explore)                   one subagent (Task is the same tool)
//	Bash(run_in_background:true)     one parameter of a call, for every
//	                                 built-in tool; * in the value is a glob

// textParams are what a tool's own specifier is about. A rule that names one
// as a parameter does not match, as in Claude Code: Bash(command:rm *) would
// miss "cd x && rm y".
var textParams = []string{"command", "file_path", "path", "url"}

// ruleParams are the names of parameters in rules, where a tool here calls
// them something else.
var ruleParams = map[string]string{"skill": "name", "subagent_type": "agent_id"}

// callArgs are a call's arguments as the tool reads them.
func callArgs(call model.ToolCall) map[string]any {
	args := map[string]any{}
	dec := json.NewDecoder(strings.NewReader(string(hooks.NormalizeInput(call.Name, callInput(call)))))
	dec.UseNumber()
	_ = dec.Decode(&args)
	if v, ok := args["background"]; ok && call.Name == "bash" { // its older name
		if on, _ := args["run_in_background"].(bool); !on {
			args["run_in_background"] = v
		}
	}
	return args
}

// decideCall is what the deny and ask rules say about a built-in tool's call,
// beyond decide. named is the skill or the subagent it is for.
func (r *PermissionRules) decideCall(tool, named string, args map[string]any) (ruleDecision, string) {
	if r == nil || strings.HasPrefix(tool, "mcp__") {
		return ruleNone, ""
	}
	matches := func(rule string) bool { return callMatches(rule, tool, named, args) }
	if deny := r.denies(); slices.ContainsFunc(deny, matches) {
		return ruleDeny, deny[slices.IndexFunc(deny, matches)]
	}
	if ask := r.askRules(); slices.ContainsFunc(ask, matches) {
		return ruleAsk, ask[slices.IndexFunc(ask, matches)]
	}
	return ruleNone, ""
}

func callMatches(rule, tool, named string, args map[string]any) bool {
	name, spec, _ := strings.Cut(strings.TrimSpace(rule), "(")
	spec = strings.TrimSpace(strings.TrimSuffix(spec, ")"))
	if !refusalCovers(strings.TrimSpace(name), tool) {
		return false
	}
	byName := tool == "skill" || tool == "task" || tool == workflowToolName
	if spec == "" || spec == "*" {
		return byName // decide knows the tools that ask permission themselves
	}
	if key, want, ok := strings.Cut(spec, ":"); ok {
		key, want = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(want)
		if to := ruleParams[key]; to != "" && byName {
			key = to
		}
		if byName && (tool == "skill" && key == "name" || tool == "task" && key == "agent_id") {
			return named != "" && nameMatches(want, named)
		}
		if !slices.Contains(textParams, key) {
			switch v := args[key].(type) {
			case string:
				if globMatch(want, v) || key == "model" && globMatch(strings.ToLower(want), strings.ToLower(v)) {
					return true
				}
			case bool, json.Number:
				if b, err := json.Marshal(v); err == nil && globMatch(want, string(b)) {
					return true
				}
			}
		}
	}
	return byName && named != "" && nameMatches(spec, named)
}

// nameMatches compares a rule with the name of a skill or subagent, and with
// the part after its last colon ("plugin:deploy"). "deploy *" is deploy with
// any arguments, and what is in a namespace of that name.
func nameMatches(spec, name string) bool {
	spec, name = strings.ToLower(skills.NormalName(strings.TrimPrefix(spec, "/"))), strings.ToLower(skills.NormalName(name))
	if server, ok := strings.CutPrefix(spec, "mcp__"); ok {
		server, ok = strings.CutSuffix(server, "__*")
		return ok && strings.HasPrefix(name, server+":")
	}
	base, any := strings.CutSuffix(spec, " *")
	if !any {
		base, any = strings.CutSuffix(spec, ":*")
	}
	short := name[strings.LastIndexByte(name, ':')+1:]
	return globMatch(base, name) || globMatch(base, short) || any && strings.HasPrefix(name, base+":")
}

// paramMatches reports whether a deny or ask rule for one parameter of an MCP
// tool, "name:value", is about a call with this input, as Claude Code
// documents it: case does not count, one element of a list is enough, and an
// object always matches. What cannot be read matches too.
func paramMatches(spec, input string) bool {
	key, want, ok := strings.Cut(spec, ":")
	key, want = strings.TrimSpace(key), strings.ToLower(strings.TrimSpace(want))
	dec := json.NewDecoder(strings.NewReader(input))
	dec.UseNumber()
	if t, err := dec.Token(); !ok || key == "" || err != nil || t != json.Delim('{') {
		return true
	}
	// Entry by entry: a server may take either of two with the same name.
	for dec.More() {
		name, err := dec.Token()
		var v any
		if err != nil || dec.Decode(&v) != nil {
			return true
		}
		if s, _ := name.(string); strings.EqualFold(strings.TrimSpace(s), key) && valueMatches(want, v) {
			return true
		}
	}
	return false
}

// valueMatches compares a value with a pattern in lower case.
func valueMatches(want string, v any) bool {
	switch v := v.(type) {
	case string:
		s := strings.ToLower(v)
		return globMatch(want, s) || globMatch(want, strings.TrimSpace(s))
	case json.Number:
		if globMatch(want, strings.ToLower(v.String())) {
			return true
		}
		n, err := v.Float64() // 5.0 and 5e0 are 5
		return err != nil || globMatch(want, strconv.FormatFloat(n, 'f', -1, 64))
	case bool:
		return globMatch(want, strconv.FormatBool(v))
	case nil:
		return globMatch(want, "null")
	case []any:
		return slices.ContainsFunc(v, func(e any) bool {
			if _, ok := e.([]any); ok {
				return true
			}
			return valueMatches(want, e)
		})
	}
	return true
}

// asksParam reports whether an ask rule for one parameter names this call of
// an MCP tool.
func (r *PermissionRules) asksParam(tool, input string) bool {
	return r != nil && slices.ContainsFunc(r.askRules(), func(rule string) bool {
		name, spec, _ := strings.Cut(strings.TrimSpace(rule), "(")
		spec = strings.TrimSpace(strings.TrimSuffix(spec, ")"))
		return spec != "" && spec != "*" && strings.HasPrefix(name, "mcp__") && ruleMatches(rule, tool, input, "", ruleAsk)
	})
}

// calledName is the skill or the subagent a call is for.
func calledName(tool string, args map[string]any) string {
	switch tool {
	case "skill":
		s, _ := args["name"].(string)
		return strings.TrimPrefix(strings.TrimSpace(s), "/")
	case "task":
		s, _ := args["agent_id"].(string)
		return strings.TrimSpace(s)
	case workflowToolName:
		if s, _ := args["name"].(string); s != "" {
			return strings.TrimPrefix(strings.TrimSpace(s), "/")
		}
		s, _ := args["script"].(string)
		m, _ := script.ReadMeta(s)
		return m.Name
	}
	return ""
}

// RefusesAgent is the deny rule against the subagent name, or "", and where
// it is from. The task tool knows a subagent by the name in the call; an id
// has its name looked up later.
func (r *PermissionRules) RefusesAgent(name string) (rule, from string) {
	if d, rule := r.decideCall("task", name, nil); d == ruleDeny {
		return rule, r.source(rule)
	}
	return "", ""
}

// asks names in a refusal the ask rule behind d, or the one that permitCall
// found for this call. "" is none: at most a hook asks.
func (r *PermissionRules) asks(ctx context.Context, d ruleDecision, rule string) string {
	if d != ruleAsk {
		hc, _ := ctx.Value(hookedCallKey{}).(hookedCall)
		return hc.asked
	}
	return "The rule " + strconv.Quote(rule) + " in " + r.source(rule) + " asks the user first. "
}

// asksToRead reports whether an ask rule names a command that only reads.
// byPath is a Read rule: it is about the file, so no answer about the program
// covers it.
func (r *PermissionRules) asksToRead(part, root string) (ask, byPath bool) {
	if d, _ := r.decide("bash", part, root); d != ruleAsk || !readOnlyCommand(part, root) {
		return false, false
	}
	files := &PermissionRules{}
	for _, rule := range r.askRules() {
		if strings.HasPrefix(rule, "Read") {
			files.Ask = append(files.Ask, rule)
		}
	}
	d, _ := files.decide("bash", part, root)
	return true, d == ruleAsk
}

// asksInside reports whether an ask rule names only what a runner of the line
// runs (sh -c 'rm x'). An answer for the runner is none about that.
func (r *PermissionRules) asksInside(line, root string) bool {
	inside := &commandLine{line: line, root: root}
	seen := &commandLine{line: line, root: root, read: true, cmds: readCommands(line)}
	return slices.ContainsFunc(r.askRules(), func(rule string) bool {
		return inside.matches(rule, "bash") && !seen.matches(rule, "bash") && !ruleMatches(rule, "bash", line, root, ruleAsk)
	})
}

// answered reports whether "don't ask again" covers what the ask rules name in
// a line. That it only reads is no answer.
func (r *PermissionRules) answered(m *Modes, session, line, root string) (yes bool) {
	if r.asksInside(line, root) {
		return false
	}
	for _, s := range splitCommand(line) {
		ask, byPath := r.asksToRead(s.text, root)
		if p, _ := sessionPrefix(s.text); p != "" && !byPath && m.allowed(session, "bash:"+p) {
			yes = true
		} else if ask {
			return false
		}
	}
	return yes
}

// askedKeys are what "don't ask again" covers in a line that an ask rule
// names: keys and scope, which leave out what only reads, unless the rule is
// about just that.
func (r *PermissionRules) askedKeys(line, root string, keys []string, scope string) ([]string, string) {
	if r.asksInside(line, root) {
		if hasSubstitution(line) {
			return nil, ""
		}
		return []string{exactLine + line}, scopeExact
	}
	var prefixes []string
	reads, exact := true, false
	for _, s := range splitCommand(line) {
		ask, byPath := r.asksToRead(s.text, root)
		if !ask && (readOnlyCommand(s.text, root) || strings.HasPrefix(s.text, "cd ")) {
			continue
		}
		p, only := sessionPrefix(s.text)
		exact = exact || only || byPath || p == ""
		if !ask {
			reads = false
		} else if !slices.Contains(prefixes, p) {
			prefixes = append(prefixes, p)
		}
	}
	switch {
	case len(prefixes) == 0 && !reads:
		return keys, scope
	case hasSubstitution(line):
		return nil, "" // it may read something else tomorrow
	case exact || !reads || len(prefixes) == 0:
		return []string{exactLine + line}, scopeExact
	}
	keys = nil
	for _, p := range prefixes {
		keys = append(keys, "bash:"+p)
	}
	return keys, joinWords(prefixes)
}

// asksAboutCall reports whether a call has to wait for the person because of
// decideCall, and so runs alone.
func asksAboutCall(cfg *Config, call model.ToolCall) bool {
	args := callArgs(call)
	d, _ := cfg.decideCall(call.Name, calledName(call.Name, args), args)
	return d == ruleAsk
}

// permitCall applies decideCall. It returns the result for the model when
// the call may not run.
func (e *EngineImpl) permitCall(ctx context.Context, cfg *Config, call model.ToolCall) (context.Context, *toolResult) {
	args := callArgs(call)
	named := calledName(call.Name, args)
	d, rule := cfg.decideCall(call.Name, named, args)
	asked := cfg.Rules.asks(ctx, d, rule)
	byName := call.Name == "skill" || call.Name == "task" || call.Name == workflowToolName
	if byName {
		d = hookedRule(ctx, d)
	}
	var r *toolResult
	switch {
	case d == ruleDeny:
		res := errorResult("Permission to use %s has been denied by the rule %q in %s. Do not try to get the same effect another way; tell the user what you needed.", call.Name, rule, cfg.Rules.source(rule))
		res.byRule(cfg.Rules, rule)
		r = &res
	case d != ruleAsk || asked == "" && effectiveMode(cfg) == core.PermBypass:
		return ctx, nil
	case asksItself(call.Name):
		// Its own question is the one to show, once.
		hc, _ := ctx.Value(hookedCallKey{}).(hookedCall)
		hc.decision, hc.asked = hooks.Ask, asked
		return context.WithValue(ctx, hookedCallKey{}, hc), nil
	default:
		detail := named
		for _, key := range []string{"args", "description"} {
			if s, _ := args[key].(string); s != "" && byName {
				detail += "\n" + s
			}
		}
		r = e.ask(ctx, cfg, permCall, call.Name, detail, true, asked)
	}
	if r != nil {
		r.refused = true
	}
	e.endRefusedTurn(cfg, r)
	return ctx, r
}

// asksItself are the tools whose calls go through permit.
func asksItself(tool string) bool {
	switch tool {
	case "bash", "read", "write", "edit", viewImageName, "web_fetch", "web_search", "auto_memory", workflowToolName, spawnToolName:
		return true
	}
	return false
}

// decideCall is that of the rules, and applies also what they say about the
// second name of a bundled skill: as in Claude Code, Skill(review) is about
// /code-review too.
func (cfg *Config) decideCall(tool, named string, args map[string]any) (ruleDecision, string) {
	d, rule := cfg.Rules.decideCall(tool, named, args)
	other := skills.OtherName(strings.ToLower(named))
	if tool != "skill" || other == "" || d == ruleDeny {
		return d, rule
	}
	sk, ok := skills.Find(cfg.Skills, named)
	if !ok {
		sk, _ = skills.Find(cfg.Skills, strings.ToLower(named))
	}
	if sk.Scope != skills.ScopeBundled {
		return d, rule
	}
	if more, its := cfg.Rules.decideCall(tool, other, map[string]any{"name": other}); more == ruleDeny || d == ruleNone {
		return more, its
	}
	return d, rule
}
