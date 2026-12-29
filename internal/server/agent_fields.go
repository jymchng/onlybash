package server

import (
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// Task metadata with the fields of an agent's own definition. They hold for its
// follow-up turns too, not for the agents it starts. agent_skills is only for
// the first turn: their text is then in the conversation.
const (
	agentTurnsKey   = "agent_max_turns"
	agentMemoryKey  = "agent_memory" // user, project or local
	agentOmitKey    = "omit_instructions"
	agentColorKey   = "color"
	agentHooksKey   = "agent_hooks"   // the file whose header has hooks
	agentServersKey = "agent_servers" // the file that writes out MCP servers
	agentSkillsKey  = "agent_skills"  // names, a line each
	agentWindowKey  = "agent_compact_window"
	agentCacheKey   = "agent_cache_ttl"
)

var agentFieldKeys = []string{agentTurnsKey, agentMemoryKey, agentOmitKey, agentColorKey, agentHooksKey, agentServersKey, agentWindowKey, agentCacheKey}

// maxAgentSkills is how many skills an agent starts with, as in Claude Code.
const maxAgentSkills = 32

// fields are the metadata of a definition's other fields; tools is what the
// agent's list of tools must have for them.
func (d *delegator) fields(file *agentdefs.Definition) (meta map[string]string, tools, warnings []string) {
	meta = map[string]string{}
	if file.MaxTurns > 0 {
		meta[agentTurnsKey] = strconv.Itoa(file.MaxTurns)
	}
	if file.AutoCompactWindow > 0 {
		meta[agentWindowKey] = strconv.Itoa(file.AutoCompactWindow)
	}
	if file.CacheTTL != "" {
		meta[agentCacheKey] = file.CacheTTL
	}
	if file.OmitClaudeMd {
		meta[agentOmitKey] = "true"
	}
	if file.Color != "" {
		meta[agentColorKey] = file.Color
	}
	if file.Hooks != nil || file.HooksError != "" {
		meta[agentHooksKey] = file.Path
	}
	x := d.exec.srv.ext
	if x == nil {
		return meta, nil, nil
	}
	if file.Memory != "" {
		if file.Memory == "user" && file.Scope == agentdefs.ScopeProject && !config.TrustedRepository(folderOf(file.Added, x.projectDir(settingsDir(d.parent)))) {
			warnings = append(warnings, "memory: user is not used: the notes are yours, and you have not trusted this repository")
		} else {
			meta[agentMemoryKey] = file.Memory
			tools = append(tools, "auto_memory")
		}
	}
	if len(file.Skills) > 0 {
		names, more := d.agentSkills(x, file.Skills)
		meta[agentSkillsKey] = strings.Join(names, "\n")
		warnings = append(warnings, more...)
	}
	var servers []string
	if len(file.MCPServers) > 0 {
		names, more := d.agentServers(x, file.MCPServers)
		servers, warnings = names, append(warnings, more...)
	}
	if len(file.Servers) > 0 {
		meta[agentServersKey] = file.Path
		names, more := d.ownServers(x, file)
		servers, warnings = append(servers, names...), append(warnings, more...)
	}
	for _, n := range servers {
		tools = append(tools, "mcp__"+mcp.SafeName(n))
	}
	return meta, tools, warnings
}

// agentSkills are the skills an agent starts with: those the model may use.
func (d *delegator) agentSkills(x *extensions, want []string) (names, warnings []string) {
	var found []skills.Skill
	if customized(d.parent) && d.parent.Metadata["disable_skills"] != "true" {
		dir := x.projectDir(settingsDir(d.parent))
		found, _ = x.skills(dir, taskFlag(d.parent), d.parent.Metadata)
	}
	for _, name := range want {
		sk, ok := skills.Find(found, strings.TrimPrefix(name, "/"))
		switch {
		case !ok || !sk.Enabled():
			warnings = append(warnings, "skills: "+strconv.Quote(name)+" is not there or is off")
		case !sk.ModelInvocable:
			warnings = append(warnings, "skills: "+strconv.Quote(name)+" is only for you to run (disable-model-invocation)")
		case slices.Contains(names, sk.Name):
		case len(names) == maxAgentSkills:
			return names, append(warnings, "skills: only the first "+strconv.Itoa(maxAgentSkills)+" are loaded")
		default:
			names = append(names, sk.Name)
		}
	}
	return names, warnings
}

// agentServers are the servers that mcpServers names, as far as a run may use
// them: those that are configured and approved.
func (d *delegator) agentServers(x *extensions, want []string) (names, warnings []string) {
	md := d.parent.Metadata
	if md[safeModeKey] == "true" {
		md = map[string]string{"strict_mcp_config": "true"}
	} else if md["bare"] == "true" {
		md = map[string]string{"mcp_config": md["mcp_config"], "strict_mcp_config": "true"}
	}
	entries := runEntries(x.projectDir(settingsDir(d.parent)), md)
	config.BlockMCP(x.projectDir(settingsDir(d.parent)), entries, taskFlag(d.parent))
	for _, name := range want {
		why := "is not configured"
		if i := slices.IndexFunc(entries, func(e mcp.Entry) bool { return e.Name == name }); i >= 0 {
			if why = notNow(&entries[i]); why == "" {
				names = append(names, name)
				continue
			}
		}
		warnings = append(warnings, "mcpServers: "+strconv.Quote(name)+" "+why)
	}
	return names, warnings
}

// applyAgentFields puts the fields of the agent's definition into its run.
func (e *Executor) applyAgentFields(cfg *runtime.Config, task *core.Task) {
	md := task.Metadata
	cfg.AgentTurns, _ = strconv.Atoi(md[agentTurnsKey])
	if n, _ := strconv.Atoi(md[agentWindowKey]); n > 0 && cfg.AutoCompactTokens > 0 { // it only lowers
		cfg.AutoCompactTokens = min(cfg.AutoCompactTokens, n)
	}
	if ttl := md[agentCacheKey]; ttl != "" && !envvar.Truthy("FORCE_PROMPT_CACHING_5M") {
		cfg.PromptCache.TTL = ttl
	}
	if md[agentSkillsKey] != "" {
		cfg.PreloadSkills = strings.Split(md[agentSkillsKey], "\n")
	}
	if md[agentOmitKey] == "true" {
		cfg.MemoryFiles = slices.DeleteFunc(slices.Clone(cfg.MemoryFiles), func(f memory.File) bool { return f.Scope != memory.ScopeManaged })
	}
	if md[agentMemoryKey] == "" || cfg.AutoMemory == nil { // off in the settings
		return
	}
	cfg.AutoMemory = nil // the project's notes are not the agent's
	notes, err := agentNotes(e.srv.ext.projectDir(settingsDir(task)), md[agentMemoryKey], md[agentDefinitionKey])
	if err != nil {
		slog.Warn("the notes of an agent cannot be used", "task_id", task.ID, "agent", md[agentDefinitionKey], "err", err)
		return
	}
	cfg.AutoMemory = notes
}

// agentNotes are the notes of the agent name, in the folder Claude Code uses.
func agentNotes(project, scope, name string) (*memory.Notes, error) {
	dir := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '-' // the : of a plugin's agent
	}, name)
	if dir == "" {
		return nil, errs.Errorf("the agent has no name")
	}
	base, folder := project, "agent-memory"
	switch scope {
	case "user":
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		base = home
	case "project":
	case "local":
		folder = "agent-memory-local"
	default:
		return nil, errs.Errorf("memory %q is not user, project or local", scope)
	}
	if base == "" {
		return nil, errs.Errorf("there is no project folder")
	}
	path := base
	for _, part := range []string{".claude", folder, dir} {
		path = filepath.Join(path, part)
		if scope == "user" {
			continue // the person's own links are fine
		}
		// A repository must not lead the notes to another place.
		if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeType != fs.ModeDir {
			return nil, errs.Errorf("%s is not a folder of the project", path)
		}
	}
	return &memory.Notes{Dir: path, Agent: name}, nil
}
