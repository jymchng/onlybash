package runtime

// On-demand MCP tools (PRD-068). The tools of a server marked
// "toolLoading": "on-demand", and those of all servers when together they are
// large (mcp_loading.go), are not sent to the model. One tool, mcp, names
// them; the model lists a server's tools, reads a tool's schema, and runs a
// tool through it. Lists and schemas are ordinary tool results, so the
// tools array, and with it the cached prefix, stays as it was.
//
// mcp is only a way to write the call. resolveMCP turns it into the bound
// mcp__server__tool call once, before anything looks at it; events, hooks,
// permission rules and the call itself all see that one name.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
)

const mcpToolName = "mcp"

// maxMCPNames bounds the server and tool names in mcp's description.
const maxMCPNames = 4 << 10

const mcpDescription = `Use the tools of connected MCP servers whose schemas are loaded on demand. Three forms:
- {"server"} lists the server's tools, with a line about each.
- {"server", "tool"} returns the tool's full description and input schema. It runs nothing.
- {"server", "tool", "arguments"} runs the tool. Pass {} for a tool that takes no arguments.
Read a tool's schema before its first use; one already in this conversation need not be read again.
Servers and their tools:
`

// onDemandTools are a run's on-demand tools, after every filter.
type onDemandTools struct {
	list []ExternalTool // sorted by server, then tool
	run  map[string]tool
	// missing says which servers did not connect, for a call to one of them.
	missing string
}

// mcpOffered reports whether an on-demand tool may be shown to the model and
// called. Every filter that takes MCP tools away by name belongs here, since
// on-demand tools are never in the registry's own list. agent_tools (PRD-066)
// filters cfg.ExternalTools before this.
func mcpOffered(cfg *Config, name string) bool {
	d, _ := cfg.Rules.decide(name, "{}", cfg.Workspace)
	return d != ruleDeny && cfg.Rules.removes(name) == ""
}

// registerMCP offers cfg's on-demand tools through the mcp tool.
func (e *EngineImpl) registerMCP(r *toolRegistry, cfg *Config, ws *Workspace) {
	o := &onDemandTools{run: map[string]tool{}, missing: missingServers(cfg)}
	for _, x := range cfg.ExternalTools {
		name := x.Schema.Name
		if _, dup := o.run[name]; !x.OnDemand || dup || r.has(name) || !mcpOffered(cfg, name) {
			continue
		}
		o.list = append(o.list, x)
		o.run[name] = checkedTool(e.externalTool(cfg, ws, x))
	}
	if len(o.list) == 0 {
		return
	}
	sort.SliceStable(o.list, func(i, j int) bool {
		a, b := o.list[i], o.list[j]
		if a.Server != b.Server {
			return a.Server < b.Server
		}
		return a.Schema.Name < b.Schema.Name
	})
	r.onDemand = o
	r.register(tool{
		schema: model.ToolSchema{
			Name:        mcpToolName,
			Description: mcpDescription + o.names(maxMCPNames),
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"server":    stringSchema("The server's name, as listed."),
					"tool":      stringSchema("The tool's name. Leave it out to list the server's tools."),
					"arguments": map[string]any{"type": "object", "description": "The tool's arguments, matching its input schema. Leave it out to read the schema."},
				},
				"required": []string{"server"},
			},
		},
		exec: func(_ context.Context, raw json.RawMessage) toolResult {
			return o.describe(raw, e.toolOutputBudget(cfg))
		},
	})
}

// checkedTool checks the arguments against the tool's schema before
// anything else: no provider guided them.
func checkedTool(t tool) tool {
	run := t.exec
	t.exec = func(ctx context.Context, raw json.RawMessage) toolResult {
		var v any
		err := json.Unmarshal(raw, &v)
		if err == nil {
			err = checkSchema(t.schema.Parameters, v, "arguments")
		}
		if err != nil {
			return schemaError(t.schema, err)
		}
		return run(ctx, raw)
	}
	return t
}

func schemaError(s model.ToolSchema, err error) toolResult {
	res := errorResult("%s was not called: %v", s.Name, err)
	res.Data["input_schema"] = s.Parameters
	return res
}

// deferred returns an on-demand tool by its bound name. There is none
// without the mcp tool, so taking mcp away takes them all away.
func (r *toolRegistry) deferred(name string) (tool, bool) {
	if t, ok := r.resources[name]; ok && r.has(resourcesName) {
		return t, true
	}
	if r.onDemand == nil || !r.has(mcpToolName) {
		return tool{}, false
	}
	t, ok := r.onDemand.run[name]
	return t, ok
}

// resolveMCP maps a call that runs an on-demand tool through mcp to the
// bound tool's name and the inner arguments; via is then "mcp". Every other
// call comes back as it was: listing, reading a schema and every mistake
// stay calls to mcp, which never runs a tool itself. A direct call to an
// on-demand tool (an older conversation has them) already has its bound
// name; if that name is ambiguous it becomes a call to mcp, which says so.
func (r *toolRegistry) resolveMCP(call model.ToolCall) (resolved model.ToolCall, via string) {
	if name := r.resourceCall(call); name != "" {
		call.Name = name
		return call, resourcesName
	}
	if _, ok := r.deferred(call.Name); ok && r.onDemand != nil {
		for _, x := range r.onDemand.list {
			if x.Schema.Name == call.Name && x.Ambiguous {
				args, _ := json.Marshal(map[string]string{"server": x.Server, "tool": call.Name})
				call.Name, call.Arguments = mcpToolName, string(args)
				break
			}
		}
		return call, ""
	}
	if call.Name != mcpToolName || r.onDemand == nil || !r.has(mcpToolName) || !json.Valid([]byte(call.Arguments)) {
		return call, ""
	}
	args, err := parseMCPCall(json.RawMessage(call.Arguments))
	if err != nil || args.Tool == "" || args.Arguments == nil {
		return call, ""
	}
	x, err := r.onDemand.find(args.Server, args.Tool)
	if err != nil {
		return call, ""
	}
	inner, err := innerArguments(args.Arguments)
	if err != nil {
		return call, ""
	}
	call.Name, call.Arguments = x.Schema.Name, string(inner)
	return call, mcpToolName
}

type mcpCall struct {
	Server string `json:"server"`
	Tool   string `json:"tool,omitempty"`
	// Arguments is nil when the call has none (or null).
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

func parseMCPCall(raw json.RawMessage) (mcpCall, error) {
	var c mcpCall
	if err := decodeArgs(raw, &c); err != nil {
		return c, err
	}
	if string(c.Arguments) == "null" {
		c.Arguments = nil
	}
	return c, nil
}

// innerArguments is the object given as arguments, also when a model wrote
// it as a string.
func innerArguments(raw json.RawMessage) (json.RawMessage, error) {
	text := strings.TrimSpace(string(raw))
	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal([]byte(text), &s); err != nil {
			return nil, errs.Errorf("arguments: %w", err)
		}
		text = strings.TrimSpace(s)
	}
	if !strings.HasPrefix(text, "{") || !json.Valid([]byte(text)) {
		return nil, errors.New("arguments must be an object")
	}
	return json.RawMessage(text), nil
}

// toolLabel is how the model sees a tool named: safe characters only.
func toolLabel(x ExternalTool) string {
	if x.Tool == "" {
		return strings.TrimPrefix(x.Schema.Name, "mcp__"+mcp.SafeName(x.Server)+"__")
	}
	return mcp.SafeName(x.Tool)
}

// server returns the tools of the server called name.
func (o *onDemandTools) server(name string) ([]ExternalTool, error) {
	var tools []ExternalTool
	var servers, matched []string
	for _, x := range o.list {
		if n := len(servers); n == 0 || servers[n-1] != x.Server {
			servers = append(servers, x.Server)
		}
		if name != x.Server && name != mcp.SafeName(x.Server) {
			continue
		}
		if n := len(matched); n == 0 || matched[n-1] != x.Server {
			matched = append(matched, x.Server)
		}
		tools = append(tools, x)
	}
	switch len(matched) {
	case 0:
		return nil, errs.Errorf("unknown server %q (available: %s%s)", name, strings.Join(servers, ", "), o.missing)
	case 1:
		return tools, nil
	}
	return nil, errs.Errorf("server name %q is ambiguous (it could be any of: %s)", name, strings.Join(matched, ", "))
}

// find returns the one tool that server and name mean. It never guesses:
// names match exactly, and one that could mean two tools is an error.
func (o *onDemandTools) find(server, name string) (ExternalTool, error) {
	tools, err := o.server(server)
	if err != nil {
		return ExternalTool{}, err
	}
	var found []ExternalTool
	names := make([]string, 0, len(tools))
	for _, x := range tools {
		names = append(names, toolLabel(x))
		if name == x.Schema.Name || name == toolLabel(x) || (x.Tool != "" && name == x.Tool) {
			found = append(found, x)
		}
	}
	if len(found) == 0 {
		return ExternalTool{}, errs.Errorf("unknown tool %q on server %s (available: %s)", name, server, strings.Join(names, ", "))
	}
	x := found[0]
	// The server's own spelling is unique even when the safe one is not.
	ownName := name == x.Tool && name != mcp.SafeName(name)
	if len(found) > 1 || (x.Ambiguous && !ownName) {
		hint := "it cannot be called until the server renames one"
		if x.Tool != mcp.SafeName(x.Tool) {
			hint = fmt.Sprintf("%q is one of them", x.Tool)
		}
		return ExternalTool{}, errs.Errorf("tool name %q is ambiguous: several tools have it once unsafe characters are replaced; %s", name, hint)
	}
	return x, nil
}

// describe answers every form of mcp that runs nothing.
func (o *onDemandTools) describe(raw json.RawMessage, budget int) toolResult {
	args, err := parseMCPCall(raw)
	if err != nil {
		return errorResult("%v", err)
	}
	if args.Tool == "" {
		tools, err := o.server(args.Server)
		if err != nil {
			return errorResult("%v", err)
		}
		if args.Arguments != nil {
			return errorResult("tool is required to run a tool; nothing was run")
		}
		return listMCPTools(args.Server, tools, budget)
	}
	x, err := o.find(args.Server, args.Tool)
	if err != nil {
		return errorResult("%v", err)
	}
	if args.Arguments != nil {
		// resolveMCP takes well-formed calls, so this one is not.
		if _, err := innerArguments(args.Arguments); err != nil {
			return schemaError(x.Schema, err)
		}
		return errorResult("%s was not called: the call was changed after its name was resolved", x.Schema.Name)
	}
	res := newResult()
	res.Data["server"] = x.Server
	res.Data["tool"] = toolLabel(x)
	res.Data["description"] = x.Schema.Description
	res.Data["input_schema"] = x.Schema.Parameters
	return res
}

func listMCPTools(server string, tools []ExternalTool, budget int) toolResult {
	names := make([]string, len(tools))
	lines := make([]string, len(tools))
	for i, x := range tools {
		names[i] = toolLabel(x)
		if x.Ambiguous && x.Tool != "" {
			names[i] = x.Tool // the only spelling that can resolve
		}
		lines[i] = names[i]
		desc := strings.TrimSuffix(x.Schema.Description, " (MCP server "+x.Server+")")
		desc, _, _ = strings.Cut(strings.TrimSpace(desc), "\n")
		if desc = strings.TrimSpace(desc); desc != "" {
			lines[i] += ": " + truncateBytes(desc, 200)
		}
	}
	text := strings.Join(lines, "\n")
	if budget > 0 && len(text) > budget/2 { // names matter more than their descriptions
		text = strings.Join(names, "\n")
	}
	text, dropped := truncateOutput(text, budget, "tools")
	res := newResult()
	res.Data["server"] = server
	res.Data["count"] = len(tools)
	res.Data["tools"] = text
	if dropped > 0 {
		res.Data["truncated_bytes"] = dropped
	}
	return res
}

// names is the list in mcp's description: a line per server with its tool
// names, at most limit bytes. The longest lines are cut to a count first.
func (o *onDemandTools) names(limit int) string {
	type row struct {
		label, line string
		tools       []string
		short       bool
	}
	var rows []row
	last := ""
	for _, x := range o.list {
		if len(rows) == 0 || x.Server != last {
			rows, last = append(rows, row{label: mcp.SafeName(x.Server)}), x.Server
		}
		r := &rows[len(rows)-1]
		r.tools = append(r.tools, toolLabel(x))
	}
	total := 0
	for i := range rows {
		rows[i].line = "- " + rows[i].label + ": " + strings.Join(rows[i].tools, ", ") + "\n"
		total += len(rows[i].line)
	}
	for total > limit {
		longest := -1
		for i, r := range rows {
			if !r.short && (longest < 0 || len(r.line) > len(rows[longest].line)) {
				longest = i
			}
		}
		if longest < 0 {
			break
		}
		r := &rows[longest]
		total -= len(r.line)
		r.line, r.short = fmt.Sprintf("- %s: %d tools (list them)\n", r.label, len(r.tools)), true
		total += len(r.line)
	}
	const more = "- and %d more servers (any wrong name lists them all)\n"
	var b strings.Builder
	for i, r := range rows {
		if total > limit && b.Len()+len(r.line)+len(more)+8 > limit {
			fmt.Fprintf(&b, more, len(rows)-i)
			break
		}
		b.WriteString(r.line)
	}
	return strings.TrimRight(b.String(), "\n")
}
