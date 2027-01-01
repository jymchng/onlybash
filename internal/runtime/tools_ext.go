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
	"slices"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// ExternalTool is a tool implemented outside the runtime, such as an MCP
// server's.
type ExternalTool struct {
	Schema model.ToolSchema
	// Server names its provider (e.g. the MCP server), for events.
	Server string
	// Source is where the definition of the server came from: a scope, "plugin",
	// "managed" or "agent".
	Source string
	// Tool is the server's own name for the tool, before it was made safe
	// for Schema.Name.
	Tool string
	// OnDemand keeps the tool out of the tools array; the model reaches it
	// through the mcp tool (PRD-068).
	OnDemand bool
	// MayDefer leaves OnDemand to ENABLE_TOOL_SEARCH.
	MayDefer bool
	// Ambiguous marks a tool whose Schema.Name another tool also has, which
	// is therefore not offered.
	Ambiguous bool
	// MaxResult is the tool's own limit for a result in the conversation, in
	// characters; 0 for the usual one.
	MaxResult int
	// NeedsPerson asks a person about every call, in every mode.
	NeedsPerson bool
	// ReadOnly is the server's word that the tool only reads: its calls may
	// run side by side. It permits nothing.
	ReadOnly bool
	// Call runs the tool. text is the result for the model; isError marks
	// a failure the tool reported. err is a transport failure.
	Call func(ctx context.Context, args json.RawMessage) (text string, isError bool, err error)
}

// maxSkillListing bounds the skill list in the tool description, so many
// skills cannot crowd out the context (Claude Code budgets this too).
const maxSkillListing = 16000

// skillTool loads skills on demand.
func (e *EngineImpl) skillTool(cfg *Config, ws *Workspace, tools *toolRegistry) (tool, bool) {
	// Skills for some files only are named when one is used: the list stays as
	// it is for the whole conversation, and so does the provider's cache.
	var listed, later []skills.Skill
	for _, s := range cfg.Skills {
		switch {
		case !s.ListedToModel():
		case s.Folder != "" || s.Paths != "":
			later = append(later, s)
		default:
			listed = append(listed, s)
		}
	}
	if len(listed)+len(later) == 0 && cfg.SkillsBelow == nil {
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
	if len(listed) == 0 {
		b.WriteString("None yet: the result of a command names those for the files it uses.\n")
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
			listed := slices.Concat(listed, later)
			if cfg.SkillsBelow != nil {
				for _, s := range cfg.SkillsBelow(ctx, "") {
					if _, dup := skills.Find(listed, s.Name); !dup && s.ListedToModel() {
						listed = append(listed, s)
					}
				}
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
			if sk.Remote != nil {
				return e.serverSkill(ctx, cfg, &sk, args.File, args.Args)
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
			if forksSkill(cfg, tools, sk) {
				return e.skillInFork(ctx, cfg, ws, tools, sk, args.Args)
			}
			before := cfg.effort
			cfg.skillEffort(sk)
			text, err := e.skillText(ctx, cfg, ws, tools, sk, args.Args, byModel)
			if err != nil {
				cfg.effort = before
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
			if len(sk.AllowedTools) > 0 && !cfg.skillsGrantNothing() {
				res.Data["allowed_tools"] = sk.Rules(cfg.skillVars()...)
			}
			if cfg.SkillUsed != nil {
				cfg.SkillUsed(sk.Name)
			}
			cfg.allowSkill(&sk)
			if len(sk.DisallowedTools) > 0 {
				res.Data["disallowed_tools"] = sk.DisallowedTools
				cfg.useSkill(sk)
			}
			return res
		},
	}, true
}

type picturesKey struct{}

// ShowPicture gives the model a picture with the result of the ExternalTool
// whose Call has ctx.
func ShowPicture(ctx context.Context, data []byte) {
	if list, ok := ctx.Value(picturesKey{}).(*[][]byte); ok {
		*list = append(*list, data)
	}
}

// externalTool adapts an ExternalTool to the registry.
func (e *EngineImpl) externalTool(cfg *Config, ws *Workspace, x ExternalTool) tool {
	return tool{
		schema: x.Schema, reads: x.ReadOnly && !x.NeedsPerson,
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var r *toolResult
			if x.NeedsPerson {
				r = e.permitPerson(ctx, cfg, x.Schema.Name, string(raw))
			} else {
				r = e.permit(ctx, cfg, permExternal, x.Schema.Name, string(raw), false)
			}
			if r != nil {
				return *r
			}
			c, moved := e.callExternal(ctx, cfg, ws, &x, raw)
			if moved != nil {
				return *moved
			}
			if c.err != nil {
				r := errorResult("%s: %v", x.Schema.Name, c.err)
				if c.asker.said != "" {
					r.Data["question"] = c.asker.said
				}
				return r
			}
			content := c.fitted(c.text)
			res := newResult()
			if c.isError {
				res = errorResult("%s", content)
			} else {
				res.Data["content"] = content
			}
			res.Data["server"], res.fitted = x.Server, true
			var shown []string
			for _, data := range c.pictures[:min(len(c.pictures), maxSentImages)] {
				ref, err := keepPicture(ws, data)
				if err != nil {
					shown = append(shown, "not shown: "+err.Error())
					continue
				}
				res.images, shown = append(res.images, ref), append(shown, ref.String())
			}
			if shown != nil {
				res.Data["images"] = shown
			}
			if c.asker.said != "" {
				res.Data["question"] = c.asker.said
			}
			return res
		},
	}
}

// userPrompt is the task input as the model receives it: a "/<skill>
// [args]" line becomes the skill's instructions, or those of several skills
// (skills.Typed), with marks before them that say what was typed;
// anything else is passed through unchanged.
func (e *EngineImpl) userPrompt(ctx context.Context, cfg *Config, ws *Workspace, tools *toolRegistry) (string, error) {
	list, args := cfg.typedSkills()
	if len(list) == 0 {
		if l, p, args := invokedPrompt(cfg); p != nil {
			return e.serverPrompt(ctx, cfg, l, p, args)
		}
		return cfg.Prompt, nil
	}
	for _, sk := range list {
		if sk.Remote == nil && !sk.Workflow {
			cfg.skillEffort(sk) // before the first text, which may name it
		}
	}
	_, line := skills.CutCommand(cfg.Prompt)
	prompt, marks := "", skills.CommandMarks(list[0].Name, line)
	for i, sk := range list {
		text, err := e.typedSkill(ctx, cfg, ws, tools, sk, args)
		if err != nil {
			return "", err
		}
		if i > 0 {
			prompt += "\n\n"
		}
		prompt += cfg.loads(sk.Name, sk.Dir, marks+text)
		marks = ""
	}
	return prompt, nil
}

// typedSkills are the skills that the prompt runs, with their arguments.
func (cfg *Config) typedSkills() ([]skills.Skill, string) {
	var md map[string]string
	if cfg.Task != nil {
		md = cfg.Task.Metadata
	}
	return skills.Typed(cfg.Skills, cfg.Prompt, md)
}

// typedSkill is what one of the skills of a prompt gives the model.
func (e *EngineImpl) typedSkill(ctx context.Context, cfg *Config, ws *Workspace, tools *toolRegistry, sk skills.Skill, args string) (string, error) {
	if sk.Remote != nil {
		return e.typedServerSkill(ctx, cfg, &sk, args)
	}
	if sk.Scope == skills.ScopeBundled && !sk.Workflow {
		text, _, err := e.bundledPrompt(ctx, cfg, ws.Workspace, sk.Name, args)
		return text, err
	}
	if sk.Workflow {
		text, err := e.typedWorkflow(ctx, cfg, ws, sk.Name, args)
		if err != nil {
			return "", errs.Errorf("/%s: %w", sk.Name, err)
		}
		return text, nil
	}
	text, err := e.skillText(ctx, cfg, ws, tools, sk, args, typedBy(cfg))
	if err != nil {
		return "", errs.Errorf("/%s: %w", sk.Name, err)
	}
	cfg.allowSkill(&sk)
	cfg.useSkill(sk)
	if cfg.SkillUsed != nil {
		cfg.SkillUsed(sk.Name)
	}
	return skillPrompt(sk, "The user invoked the %q skill (directory: %s). "+loadedNote+"Its instructions:\n\n", text), nil
}

// skillPrompt is a skill's text as a prompt, after intro, which takes its name
// and directory.
func skillPrompt(sk skills.Skill, intro, text string) string {
	return skillFiles(&sk, fmt.Sprintf(intro, sk.Name, sk.Dir)+text)
}

func skillFiles(sk *skills.Skill, text string) string {
	if files := sk.Files(); len(files) > 0 {
		text += "\n\nFiles in the skill's directory (read them with the skill tool's \"file\" argument): " + strings.Join(files, ", ")
	}
	return text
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
