package server

import (
	"context"
	"errors"
	"io/fs"
	"strings"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/plugins"
	"github.com/jymchng/onlybash/internal/skills"
)

// about is what a turn has of MCP servers and plugins, for a client that
// asked with MetaDescribe. The names are those of Claude Code's system/init
// line, which onlybash -p writes from it.
func (x *extensions) about(ctx context.Context, md map[string]string, servers []mcp.Status) map[string]any {
	list, skipped := []map[string]any{}, []map[string]any{}
	for i := range servers {
		s := &servers[i]
		state := s.State
		switch {
		case s.Scope == mcp.ScopeDynamic && s.Invalid:
			skipped = append(skipped, map[string]any{"name": s.Name, "type": "invalid_config", "message": s.Error})
			continue
		case state == mcp.StateNeedsApproval, state == mcp.StateStarting:
			state = "pending"
		case state == mcp.StateFailed && s.OAuth && !s.SignedIn:
			state = "needs-auth"
		case state == mcp.StateBlocked:
			state = mcp.StateDisabled // a script knows no other word for one that is kept off
		}
		list = append(list, map[string]any{"name": s.Name, "status": state})
	}
	out := map[string]any{"mcp_servers": list}
	if len(skipped) > 0 {
		out["mcp_server_errors"] = skipped
	}

	loaded := []map[string]any{}
	if x.localProjects && md["bare"] != "true" && md[safeModeKey] != "true" {
		dir := x.projectDir(md[ProjectDirKey])
		on, problems := config.Plugins(dir)
		var given []*plugins.Plugin
		if raw := md["plugin_dirs"]; raw != "" {
			var bad []error
			given, bad = config.DirPlugins(ctx, strings.Split(raw, "\n"), dir)
			problems = append(problems, bad...)
		}
		hidden := map[string]bool{} // by one from --plugin-dir
		for _, p := range given {
			hidden[p.Name] = true
		}
		for i, p := range append(on, given...) {
			if i >= len(on) || !hidden[p.Name] {
				loaded = append(loaded, map[string]any{"name": p.Name, "path": p.Root})
			}
		}
		if len(problems) > 0 {
			out["plugin_errors"] = pluginErrors(problems)
		}
	}
	out["plugins"] = loaded
	return out
}

func pluginErrors(problems []error) []map[string]any {
	out := make([]map[string]any, len(problems))
	for i, err := range problems {
		var p config.PluginProblem
		_ = errors.As(err, &p) // without a name: all plugins are off
		out[i] = map[string]any{"plugin": p.Plugin, "type": "generic-error", "message": err.Error()}
		if errors.Is(err, fs.ErrNotExist) {
			out[i]["type"] = "path-not-found"
		}
		if p.Path != "" {
			out[i]["path"] = p.Path
		}
	}
	return out
}

// typedNames are the skills, commands and MCP prompts a prompt can start with "/name".
func typedNames(task *core.Task, list []skills.Skill, servers []*mcp.Live) []string {
	names := []string{}
	if task.Metadata["disable_skills"] == "true" {
		return names
	}
	for i := range list {
		if list[i].UserInvocable && list[i].Mode != skills.ModeOff {
			names = append(names, list[i].Name)
		}
	}
	for _, l := range servers {
		for i := range l.Prompts {
			_, name := mcp.CommandNames(l.Name, l.Prompts[i].Name)
			names = append(names, name)
		}
	}
	return names
}

// skillNames are the skills that the person or the model can use.
func skillNames(task *core.Task, list []skills.Skill) []string {
	names := []string{}
	for i := range list {
		if task.Metadata["disable_skills"] != "true" && list[i].Enabled() {
			names = append(names, list[i].Name)
		}
	}
	return names
}

func definitionNames(defs []agentdefs.Definition) []string {
	names := make([]string, len(defs))
	for i := range defs {
		names[i] = defs[i].Name
	}
	return names
}
