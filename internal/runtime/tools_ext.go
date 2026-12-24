package runtime

// Skills and external (MCP) tools, as Claude Code offers them.
//
// Skills: the skill tool's description lists every skill's name and
// description; the model loads a skill's instructions (and any file beside
// them) only when it decides the skill is relevant. Nothing in the runtime
// says when to use one: that stays the model's call. A user prompt of the
// form "/<skill> [arguments]" is expanded to the skill's instructions, as
// typing a skill's slash command does in Claude Code.
//
// External tools are offered under their own names (mcp__server__tool) with
// the server's schema. A call goes through the approval gate when the
// policy is "always"; the user configured the server, which is consent for
// the "sensitive" default.

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// ExternalTool is a tool implemented outside the runtime, such as an MCP
// server's.
type ExternalTool struct {
	Schema model.ToolSchema
	// Server names its provider (e.g. the MCP server), for events.
	Server string
	// Tool is the server's own name for the tool, before it was made safe
	// for Schema.Name.
	Tool string
	// OnDemand keeps the tool out of the tools array; the model reaches it
	// through the mcp tool (PRD-068).
	OnDemand bool
	// Ambiguous marks a tool whose Schema.Name another tool also has, which
	// is therefore not offered.
	Ambiguous bool
	// Call runs the tool. text is the result for the model; isError marks
	// a failure the tool reported. err is a transport failure.
	Call func(ctx context.Context, args json.RawMessage) (text string, isError bool, err error)
}

// maxSkillListing bounds the skill list in the tool description, so many
// skills cannot crowd out the context (Claude Code budgets this too).
const maxSkillListing = 16000

// skillTool loads skills on demand.
func (e *EngineImpl) skillTool(cfg *Config, ws *Workspace, tools *toolRegistry) (tool, bool) {
	var listed []skills.Skill
	for _, s := range cfg.Skills {
		if s.ListedToModel() {
			listed = append(listed, s)
		}
	}
	if len(listed) == 0 {
		return tool{}, false
	}
	var b strings.Builder
	b.WriteString(skillDescription)
	b.WriteString("Available skills:\n")
	for i, s := range listed {
		line := s.ListingLine()
		if b.Len()+len(line) > maxSkillListing {
			fmt.Fprintf(&b, "- … %d more (call with any name to list them all)\n", len(listed)-i)
			break
		}
		b.WriteString(line)
	}
	return tool{
		schema: model.ToolSchema{
			Name:        "skill",
			Description: strings.TrimRight(b.String(), "\n"),
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": stringSchema("The skill's name, as listed."),
					"file": stringSchema("Optional: a file inside the skill's directory to read instead of its instructions, e.g. reference.md."),
					"args": stringSchema("Optional arguments for the skill; replaces $ARGUMENTS in its instructions."),
				},
				"required": []string{"name"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args struct {
				Name string `json:"name"`
				File string `json:"file,omitempty"`
				Args string `json:"args,omitempty"`
			}
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			sk, ok := skills.Find(listed, strings.TrimPrefix(strings.TrimSpace(args.Name), "/"))
			if !ok {
				names := make([]string, len(listed))
				for i, s := range listed {
					names[i] = s.Name
				}
				sort.Strings(names)
				return errorResult("no skill %q (available: %s)", args.Name, strings.Join(names, ", "))
			}
			res := newResult()
			res.Data["name"] = sk.Name
			res.Data["dir"] = sk.Dir
			if args.File != "" {
				text, err := sk.ReadFile(args.File)
				if err != nil {
					return errorResult("%v", err)
				}
				content, dropped := truncateOutput(text, e.toolOutputBudget(cfg), "file")
				res.Data["file"] = args.File
				res.Data["content"] = content
				if dropped > 0 {
					res.Data["truncated_bytes"] = dropped
				}
				return res
			}
			text, err := e.skillText(ctx, cfg, ws, tools, sk, args.Args)
			if err != nil {
				return errorResult("%v", err)
			}
			content, dropped := truncateOutput(text, e.toolOutputBudget(cfg), "instructions")
			res.Data["instructions"] = content
			if dropped > 0 {
				res.Data["truncated_bytes"] = dropped
			}
			if files := sk.Files(); len(files) > 0 {
				res.Data["files"] = files
			}
			if len(sk.AllowedTools) > 0 {
				res.Data["allowed_tools"] = sk.AllowedTools
			}
			if len(sk.DisallowedTools) > 0 {
				res.Data["disallowed_tools"] = sk.DisallowedTools
				cfg.useSkill(sk)
			}
			return res
		},
	}, true
}

// externalTool adapts an ExternalTool to the registry.
func (e *EngineImpl) externalTool(cfg *Config, x ExternalTool) tool {
	return tool{
		schema: x.Schema,
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			if r := e.permit(ctx, cfg, permExternal, x.Schema.Name, string(raw), false); r != nil {
				return *r
			}
			said := ""
			text, isError, err := x.Call(mcp.WithAsker(ctx, serverAsker(cfg, x.Server, &said)), raw)
			if err != nil {
				return errorResult("%s: %v", x.Schema.Name, err)
			}
			content, dropped := truncateOutput(text, e.toolOutputBudget(cfg), "content")
			res := newResult()
			if isError {
				res = errorResult("%s", content)
			} else {
				res.Data["content"] = content
			}
			res.Data["server"] = x.Server
			if said != "" {
				res.Data["question"] = said
			}
			if dropped > 0 {
				res.Data["truncated_bytes"] = dropped
			}
			return res
		},
	}
}

// userPrompt is the task input as the model receives it: a "/<skill>
// [args]" line becomes the skill's instructions, with marks before them;
// anything else is passed through unchanged.
func (e *EngineImpl) userPrompt(ctx context.Context, cfg *Config, ws *Workspace, tools *toolRegistry) (string, error) {
	sk, args, ok := invokedSkill(cfg)
	if !ok {
		if l, p, args := invokedPrompt(cfg); p != nil {
			return e.serverPrompt(ctx, cfg, l, p, args)
		}
		return cfg.Prompt, nil
	}
	text, err := e.skillText(ctx, cfg, ws, tools, sk, args)
	if err != nil {
		return "", errs.Errorf("/%s: %w", sk.Name, err)
	}
	cfg.useSkill(sk)
	var b strings.Builder
	b.WriteString(skills.CommandMarks(sk.Name, args))
	fmt.Fprintf(&b, "The user invoked the %q skill (directory: %s). Its instructions:\n\n", sk.Name, sk.Dir)
	b.WriteString(text)
	if files := sk.Files(); len(files) > 0 {
		fmt.Fprintf(&b, "\n\nFiles in the skill's directory (read them with the skill tool's \"file\" argument): %s", strings.Join(files, ", "))
	}
	return b.String(), nil
}

// unknownCommandNote tells the model that a prompt written as "/name" ran
// nothing. The terminal app stops such a line itself; -p, stream-json and
// background sessions send it on, as Claude Code's do.
func unknownCommandNote(cfg *Config) string {
	if cfg.Task != nil && cfg.Task.Metadata["disable_skills"] == "true" {
		return "" // --disable-slash-commands: the text is only text
	}
	name, ok := skills.CommandName(cfg.Prompt)
	if !ok {
		return ""
	}
	if sk, found := skills.Find(cfg.Skills, name); found && sk.UserInvocable && sk.Enabled() {
		return ""
	}
	if _, p, _ := invokedPrompt(cfg); p != nil {
		return ""
	}
	return fmt.Sprintf("\n\n<system-reminder>\nThe message above starts with /%s, which is not a command or skill that can run in this session. Nothing was run for it.\n</system-reminder>", name)
}

// invokedSkill is the skill a "/<skill> [args]" prompt names.
func invokedSkill(cfg *Config) (sk skills.Skill, args string, ok bool) {
	word, args := skills.CutCommand(cfg.Prompt)
	name, ok := strings.CutPrefix(word, "/")
	if !ok {
		return sk, "", false
	}
	sk, ok = skills.Find(cfg.Skills, name)
	return sk, args, ok && sk.UserInvocable && sk.Enabled()
}
