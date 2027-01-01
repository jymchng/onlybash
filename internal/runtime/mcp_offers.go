package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Resources and prompts of MCP servers. Rules and hooks see each use as a call
// of the server, "mcp__server__resources/read", so what is said about the
// server's tools holds for them.

const resourcesName = "mcp_resources"

const resourcesDescription = `List and read the resources of connected MCP servers. Three forms:
- {} lists the resources of all servers, {"server"} those of one.
- {"server", "uri"} reads a resource.
Servers with resources: `

// registerResources offers the resources of the servers that have some.
func (e *EngineImpl) registerResources(r *toolRegistry, cfg *Config) {
	var servers []*mcp.Live
	var names []string
	for _, l := range cfg.MCP {
		rule := l.RuleName(mcp.ResourceRead)
		if len(l.Resources) == 0 || r.resources[rule].exec != nil || !mcpOffered(cfg, rule) || !agentToolAllowed(cfg, rule) {
			continue
		}
		if r.resources == nil {
			r.resources = map[string]tool{}
		}
		servers, names = append(servers, l), append(names, l.Name)
		r.resources[rule] = tool{exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var a resourceArgs
			if err := decodeArgs(raw, &a); err != nil {
				return errorResult("%v", err)
			}
			if a.Server != l.Name { // changed by a hook
				return errorResult("server is %q", l.Name)
			}
			if r := e.permit(ctx, cfg, permExternal, rule, string(raw), false); r != nil {
				return *r
			}
			text, err := l.Read(ctx, a.URI)
			if err != nil {
				return errorResult("%s: %v", a.URI, err)
			}
			return e.resourceResult(cfg, text)
		}}
	}
	if len(servers) == 0 {
		return
	}
	r.resourceOf = servers
	r.register(tool{
		schema: model.ToolSchema{
			Name:        resourcesName,
			Description: resourcesDescription + strings.Join(names, ", "),
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"server": stringSchema("The server's name, as listed."),
					"uri":    stringSchema("The resource to read. Leave it out to list."),
				},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var a resourceArgs
			if err := decodeArgs(raw, &a); err != nil {
				return errorResult("%v", err)
			}
			if a.URI != "" || a.Server != "" && !slices.Contains(names, a.Server) {
				return errorResult("server must be one of: %s", strings.Join(names, ", "))
			}
			var b strings.Builder
			for _, l := range servers {
				if a.Server == "" || a.Server == l.Name {
					listResources(ctx, &b, l)
				}
			}
			return e.resourceResult(cfg, b.String())
		},
	})
}

type resourceArgs struct {
	Server string `json:"server"`
	URI    string `json:"uri"`
}

func listResources(ctx context.Context, b *strings.Builder, l *mcp.Live) {
	list, err := l.List(ctx)
	fmt.Fprintf(b, "Server %s:\n", l.Name)
	if err != nil {
		fmt.Fprintf(b, "  failed: %v\n", err)
		return
	}
	for _, r := range list {
		b.WriteString("- " + r.URI)
		for _, s := range []string{r.Name, r.MimeType, r.Description} {
			if s != "" {
				b.WriteString(" · " + s)
			}
		}
		b.WriteString("\n")
	}
}

func (e *EngineImpl) resourceResult(cfg *Config, text string) toolResult {
	res := newResult()
	text, dropped := truncateOutput(text, e.toolOutputBudget(cfg), "content")
	res.Data["content"] = text
	if dropped > 0 {
		res.Data["truncated_bytes"] = dropped
	}
	return res
}

// resourceCall is the name under which a call that reads a resource runs, ""
// for every other call.
func (r *toolRegistry) resourceCall(call model.ToolCall) string {
	var a resourceArgs
	if call.Name != resourcesName || !r.has(resourcesName) || decodeArgs(json.RawMessage(call.Arguments), &a) != nil || a.URI == "" {
		return ""
	}
	for _, l := range r.resourceOf {
		if l.Name == a.Server {
			return l.RuleName(mcp.ResourceRead)
		}
	}
	return ""
}

// permitNamed is what the rules say of something a person named: they need no
// other permission, as for a mentioned file.
func (e *EngineImpl) permitNamed(ctx context.Context, cfg *Config, name string, detail any) *toolResult {
	raw, _ := json.Marshal(detail)
	switch d, rule := cfg.Rules.decide(name, string(raw), cfg.Workspace); d {
	case ruleDeny:
		r := errorResult("denied by the rule %q", rule)
		return &r
	case ruleAsk:
		return e.ask(ctx, cfg, permExternal, name, string(raw), true, cfg.Rules.asks(ctx, d, rule))
	}
	return nil
}

// mentionResource reads a resource named as "@server:uri", as mentionFile
// does a file.
func (e *EngineImpl) mentionResource(ctx context.Context, cfg *Config, l *mcp.Live, word, uri string) (line, text, why string) {
	if cfg.MentionsOff {
		return "", "", "mentions are turned off"
	}
	if r := e.permitNamed(ctx, cfg, l.RuleName(mcp.ResourceRead), resourceArgs{l.Name, uri}); r != nil {
		if why, _ = r.Data["error"].(string); !strings.HasPrefix(why, "denied by") {
			why = "not permitted"
		}
		return "", "", why
	}
	text, err := l.Read(ctx, uri)
	if err != nil {
		return "", "", truncateRunes(termtext.Printable(strings.Join(strings.Fields(err.Error()), " ")), 200)
	}
	n := countLines(text)
	return fmt.Sprintf("Read %s (%d %s", word, n, pluralWord(n, "line", "lines")),
		fmt.Sprintf("<resource server=%q uri=%q>\n%s\n</resource>", l.Name, uri, strings.TrimSuffix(text, "\n")), ""
}

// invokedPrompt is the server's prompt that a "/server:prompt words" or
// "/mcp__server__prompt words" line names. A skill of that name goes first.
func invokedPrompt(cfg *Config) (*mcp.Live, *mcp.Prompt, string) {
	word, args := skills.CutCommand(cfg.Prompt)
	name, ok := strings.CutPrefix(word, "/")
	if !ok || !cfg.MCPCommands || cfg.Task != nil && cfg.Task.Metadata["disable_skills"] == "true" {
		return nil, nil, ""
	}
	l, p := mcp.Command(cfg.MCP, name)
	return l, p, args
}

// serverPrompt is the text of a server's prompt, as the message of the person
// who chose it.
func (e *EngineImpl) serverPrompt(ctx context.Context, cfg *Config, l *mcp.Live, p *mcp.Prompt, args string) (string, error) {
	name, _ := mcp.CommandNames(l.Name, p.Name)
	if r := e.permitNamed(ctx, cfg, l.RuleName(mcp.PromptGet), map[string]string{"server": l.Name, "name": p.Name}); r != nil {
		return "", errs.Errorf("/%s: %v", name, r.Data["error"])
	}
	text, err := l.Prompt(ctx, p, args)
	if err != nil {
		return "", errs.Errorf("/%s: %w", name, err)
	}
	return cfg.loads(name, "", skills.CommandMarks(name, args)+fmt.Sprintf("The user ran the prompt %q of the MCP server %q. Its text:\n\n", p.Name, l.Name)+text), nil
}
