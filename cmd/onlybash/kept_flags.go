package main

import (
	"context"
	"flag"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/server"
	"github.com/jymchng/onlybash/internal/tui"
)

// keptFlags are the flags that conversation s keeps, from its turns. They are
// refused, and nothing goes on without them, when they cannot be used any more.
func keptFlags(s *core.Session, tasks []*core.Task, elsewhere bool) (map[string]string, error) {
	kept, err := server.KeptFlags(s, tasks)
	if err != nil {
		return nil, errs.Errorf("the flags this conversation was started with cannot be read, so it is not opened: %w", err)
	}
	kept = tui.PickFlags(kept)
	delete(kept, core.MetaNarrowed) // of the terminal that sent that prompt
	if _, err := config.ParseTaskFlag(kept["settings"], false); err != nil {
		return nil, errs.Errorf("the --settings this conversation was started with cannot be read, so it is not opened: %w", err)
	}
	if elsewhere {
		return kept, nil // its folders are on that computer
	}
	isDir := func(d string) bool { fi, err := os.Stat(d); return err == nil && fi.IsDir() }
	for _, d := range splitLines(kept["plugin_dirs"]) {
		if !isDir(d) {
			return nil, errs.Errorf("this conversation was started with --plugin-dir %s, which is not there any more, so it is not opened: put the folder back", d)
		}
	}
	if dirs := slices.DeleteFunc(splitLines(kept["add_dirs"]), func(d string) bool { return !isDir(d) }); len(dirs) > 0 {
		kept["add_dirs"] = strings.Join(dirs, "\n")
	} else {
		delete(kept, "add_dirs") // it only allowed something
	}
	return kept, nil
}

func splitLines(s string) []string {
	return slices.DeleteFunc(strings.Split(s, "\n"), func(l string) bool { return l == "" })
}

// readKept is tui.Keeping.Read: what the conversation keeps, less what the
// terminal's own flags leave out.
func readKept(elsewhere bool) func(context.Context, *client.Client, string, map[string]string) (map[string]string, error) {
	return func(ctx context.Context, c *client.Client, id string, own map[string]string) (map[string]string, error) {
		s, err := c.GetSession(ctx, id)
		if err != nil {
			return nil, err
		}
		tasks, err := c.ListTasks(ctx, map[string]string{"session_id": id})
		if err != nil {
			return nil, err
		}
		kept, err := keptFlags(s, tasks, elsewhere)
		if err != nil {
			return nil, err
		}
		return narrowed(kept, own)
	}
}

func narrowed(kept, own map[string]string) (map[string]string, error) {
	out, err := server.StricterFlags(kept, own)
	if err != nil {
		return nil, errs.Errorf("the flags of this conversation and of this terminal do not go together: %w", err)
	}
	out = tui.PickFlags(out)
	if !maps.Equal(out, tui.PickFlags(kept)) {
		out[core.MetaNarrowed] = "true" // for the prompts of this terminal only
	}
	return out, nil
}

// opening is tui.Options.Opening: the folder of session id, "" on another
// computer, and why a terminal with own cannot open it.
func opening(elsewhere bool) tui.Opening {
	return func(ctx context.Context, c *client.Client, id string, own *tui.OwnFlags) (string, error) {
		s, err := c.GetSession(ctx, id)
		if err != nil {
			return "", err
		}
		tasks, err := c.ListTasks(ctx, map[string]string{"session_id": id})
		if err != nil {
			return "", err
		}
		kept, err := keptFlags(s, tasks, elsewhere)
		if err == nil {
			_, err = narrowed(kept, own.Flags)
		}
		if err != nil {
			return "", err
		}
		// What is running there already was not started under these.
		for _, f := range [][2]string{{"restricted", "--restricted"}, {"safe_mode", "--safe-mode"}, {"bare", "--bare"}} {
			if own.Flags[f[0]] == "true" && kept[f[0]] != "true" {
				return "", errs.Errorf("this terminal was started with %s, and that session runs without it. Open it from another terminal: onlybash attach %s", f[1], id)
			}
		}
		if own.RefusesMode(s.PermissionMode) {
			return "", errs.Errorf("that session is in the mode %s, which the --settings of this terminal do not allow. Open it from another terminal: onlybash attach %s", s.PermissionMode, id)
		}
		if elsewhere {
			return "", nil
		}
		return sessionDir(s, tasks), nil
	}
}

// sessionDir is the folder a conversation works in, "" when nothing says so.
func sessionDir(s *core.Session, tasks []*core.Task) string {
	dir := s.Workspace
	for _, t := range tasks {
		if t.ParentTaskID == "" && t.Metadata["project_dir"] != "" {
			dir = t.Metadata["project_dir"]
		}
	}
	return dir
}

// flagKeys are the names on the command line of the flags that a conversation
// keeps, with their keys.
var flagKeys = map[string]string{"disallowed-tools": "disallowed_tools", "disallowedTools": "disallowed_tools", "allowed-tools": "allowed_tools", "allowedTools": "allowed_tools",
	"tools": "tools", "settings": "settings", "autocompact": "settings", "setting-sources": "setting_sources", "bare": "bare", "safe-mode": "safe_mode", "restricted": "restricted",
	"add-dir": "add_dirs", "mcp-config": "mcp_config", "strict-mcp-config": "strict_mcp_config", "plugin-dir": "plugin_dirs", "plugin-url": "plugin_dirs", "disable-slash-commands": "disable_skills",
	"require-hooks": "require_hooks", "fallback-model": "fallback_model", "agents": "agents", "system-prompt": "system_prompt", "system-prompt-file": "system_prompt",
	"append-system-prompt": "append_system_prompt", "append-system-prompt-file": "append_system_prompt"}

// withKept are the flags a start goes on with: those it was given, and the
// conversation's for the others.
func withKept(fs *flag.FlagSet, given, kept map[string]string) map[string]string {
	out := maps.Clone(kept)
	fs.Visit(func(f *flag.Flag) {
		if k := flagKeys[f.Name]; k != "" {
			delete(out, k)
		}
	})
	maps.Copy(out, given)
	if out["restricted"] == "true" {
		delete(out, "plugin_dirs") // it has none
	}
	return out
}

// movedKept writes the flags of a conversation that keeps its own for the start
// in another folder. --add-dir and the lists of rules go as they always do.
func movedKept(args []string, v *movedFlags, kept map[string]string) []string {
	v.settings, v.mcpConfig, v.agents = kept["settings"], kept["mcp_config"], kept["agents"]
	v.systemPrompt, v.appendSystemPrompt, v.pluginDirs = kept["system_prompt"], kept["append_system_prompt"], splitLines(kept["plugin_dirs"])
	for _, name := range keptAsFlag {
		value := kept[flagKeys[name]]
		if name == "tools" && value == "none" {
			args = append(args, "--tools=")
			continue
		}
		args = addFlag(args, name, value)
	}
	return args
}

// keptAsFlag are the flags that movedArgs otherwise takes from the command line.
var keptAsFlag = []string{"restricted", "safe-mode", "bare", "tools", "setting-sources", "strict-mcp-config", "disable-slash-commands", "require-hooks", "fallback-model"}

// sourceNames are the files that --setting-sources names, "none" for none of
// them and nil for all.
func sourceNames(list string) (names []string) {
	for _, s := range strings.Split(list, ",") {
		if s = strings.TrimSpace(s); s != "" {
			names = append(names, s)
		}
	}
	if len(names) == 0 && list != "" {
		return []string{"none"}
	}
	return names
}
