package tui

import (
	"context"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A conversation in the background keeps the flags it was started with, as in
// Claude Code: who opens it again goes on with them.

// keptFlags are the flags that go along, by their keys in a prompt's metadata.
var keptFlags = [][2]string{
	{runtime.RestrictedKey, "--restricted"}, {"safe_mode", "--safe-mode"}, {"bare", "--bare"},
	{"disallowed_tools", "--disallowedTools"}, {"tools", "--tools"}, {"allowed_tools", "--allowedTools"},
	{"settings", "--settings"}, {"setting_sources", "--setting-sources"}, {"add_dirs", "--add-dir"},
	{"mcp_config", "--mcp-config"}, {"strict_mcp_config", "--strict-mcp-config"}, {"plugin_dirs", "--plugin-dir"},
	{"disable_skills", "--disable-slash-commands"}, {"require_hooks", "--require-hooks"}, {"fallback_model", "--fallback-model"},
	{"agents", "--agents"}, {"system_prompt", "--system-prompt"}, {"append_system_prompt", "--append-system-prompt"},
}

// keptKeys are limits of a session that an agent started: no flag names them.
var keptKeys = []string{runtime.AgentToolsKey, "sandbox_dirs"}

// OwnFlags are a terminal's own flags, while it goes on with those of a
// conversation.
type OwnFlags struct {
	Flags       map[string]string
	Settings    *config.Settings
	AllowBypass bool
	NoAuto      bool
}

// Keeping is what a client needs for conversations that keep their flags.
type Keeping struct {
	// Read reads the flags that a conversation goes on with in a terminal that
	// has own.
	Read func(ctx context.Context, c *client.Client, sessionID string, own map[string]string) (map[string]string, error)
	// Own are the terminal's while it goes on with others, else nil.
	Own    *OwnFlags
	limits map[string]string // see keptKeys
	viewed *viewedFlags
}

func (o *Options) kept() Keeping {
	if o.Keep == nil {
		return Keeping{}
	}
	return *o.Keep
}

// keep changes it for o and not for its copies.
func (o *Options) keep(change func(*Keeping)) {
	k := o.kept()
	change(&k)
	o.Keep = &k
}

// PickFlags are those of a prompt's metadata that a conversation can keep.
func PickFlags(meta map[string]string) map[string]string {
	out := map[string]string{}
	for _, f := range keptFlags {
		if v := meta[f[0]]; v != "" {
			out[f[0]] = v
		}
	}
	for _, k := range keptKeys {
		if v := meta[k]; v != "" {
			out[k] = v
		}
	}
	return out
}

// Flags are the flags of o as the metadata of a prompt has them.
func (o *Options) Flags() map[string]string { return PickFlags(taskMetadata(o)) }

// SetFlags gives o these flags and no others.
func (o *Options) SetFlags(f map[string]string) {
	lines := func(k string) []string {
		if f[k] == "" {
			return nil
		}
		return strings.Split(f[k], "\n")
	}
	on := func(k string) bool { return f[k] == "true" }
	o.Restricted, o.SafeMode, o.Bare = on(runtime.RestrictedKey), on("safe_mode"), on("bare")
	o.DisallowedTools, o.AllowedTools, o.Tools = lines("disallowed_tools"), lines("allowed_tools"), f["tools"]
	o.Settings, o.SettingSources, o.AddDirs = f["settings"], f["setting_sources"], lines("add_dirs")
	o.MCPConfig, o.StrictMCPConfig, o.PluginDirs = f["mcp_config"], on("strict_mcp_config"), lines("plugin_dirs")
	o.DisableSlashCommands, o.RequireHooks, o.FallbackModel = on("disable_skills"), on("require_hooks"), f["fallback_model"]
	o.Agents, o.SystemPrompt, o.AppendSystemPrompt = f["agents"], f["system_prompt"], f["append_system_prompt"]
	if o.SettingSources == "none" {
		o.SettingSources = "," // as the flag says it
	}
	o.SetLimits(f)
}

// SetLimits gives o the limits in f that no flag names.
func (o *Options) SetLimits(f map[string]string) {
	limits := map[string]string{}
	for _, k := range keptKeys {
		if f[k] != "" {
			limits[k] = f[k]
		}
	}
	if len(limits) > 0 || o.Keep != nil {
		o.keep(func(k *Keeping) { k.limits = limits })
	}
}

// Limits reports whether the metadata of a prompt has a flag that takes
// something away.
func Limits(meta map[string]string) bool {
	return slices.ContainsFunc([]string{runtime.RestrictedKey, "safe_mode", "bare", "disallowed_tools", "tools", "settings", "setting_sources", "strict_mcp_config", "disable_skills", "require_hooks"},
		func(k string) bool { return meta[k] != "" })
}

// KeptNames are the flags in kept that own does not have the same way.
func KeptNames(kept, own map[string]string) (names []string) {
	for _, f := range keptFlags {
		if kept[f[0]] != "" && kept[f[0]] != own[f[0]] {
			names = append(names, f[1])
		}
	}
	return names
}

// KeptNote says which flags a conversation goes on with, "" for none.
func KeptNote(kept, own map[string]string) string {
	if names := KeptNames(kept, own); len(names) > 0 {
		return i18n.F("This conversation keeps the flags it was started with: %s", strings.Join(names, ", "))
	}
	return ""
}

// ownFlags are the terminal's own flags, whichever conversation it shows.
func (m *model) ownFlags() map[string]string {
	if own := m.opts.kept().Own; own != nil {
		return own.Flags
	}
	return m.opts.Flags()
}

// takeFlags goes on with a conversation's flags; nil gives the terminal its own
// back.
func (m *model) takeFlags(kept map[string]string) {
	o := &m.opts
	own := o.kept().Own
	if kept == nil {
		if own == nil {
			return
		}
		o.SetFlags(own.Flags)
		config.UseFlag(own.Settings)
		o.AllowBypass, o.NoAuto = own.AllowBypass, own.NoAuto
		o.keep(func(k *Keeping) { k.Own = nil })
	} else {
		if own == nil {
			own = &OwnFlags{Flags: o.Flags(), Settings: config.FlagInUse(), AllowBypass: o.AllowBypass, NoAuto: o.NoAuto}
			o.keep(func(k *Keeping) { k.Own = own })
		}
		o.SetFlags(kept)
		o.AllowBypass, o.NoAuto = own.AllowBypass, own.NoAuto
		config.UseFlag(own.Settings)
		if kept["settings"] != own.Flags["settings"] {
			s, _ := config.ParseTaskFlag(kept["settings"], false) // it was read with the flags
			config.UseFlag(s)
			if s != nil && s.Permissions != nil {
				o.AllowBypass = o.AllowBypass && s.Permissions.DisableBypassPermissionsMode != "disable"
				o.NoAuto = o.NoAuto || s.Permissions.DisableAutoMode == "disable"
			}
		}
		o.AllowBypass = o.AllowBypass && !o.Restricted
	}
	if o.Permission == core.PermBypass && !o.AllowBypass || o.Permission == core.PermAuto && o.NoAuto {
		o.Permission = core.PermManual
	}
	m.repos = workspaceRepos(o.Workspace, o.AddDirs, 20)
}

// keptBy reads the flags that conversation id goes on with in a terminal that
// has own.
func keptBy(ctx context.Context, o *Options, c *client.Client, id string, own map[string]string) (map[string]string, error) {
	read := o.kept().Read
	if read == nil {
		return nil, nil
	}
	return read(ctx, c, id, own)
}

// putFlags gives the metadata of a prompt these flags and no others; nil leaves
// it as it is.
func putFlags(meta, flags map[string]string) {
	if flags == nil {
		return
	}
	for _, f := range keptFlags {
		delete(meta, f[0])
	}
	for k, v := range flags {
		meta[k] = v
	}
}

// viewedFlags are those of the conversation that the hub shows.
type viewedFlags struct {
	session string
	flags   map[string]string
}

// flagRules are the rules of --allowedTools or --disallowedTools that hold in
// the conversation on screen.
func (m *model) flagRules(key string, own []string) []string {
	if v := m.opts.kept().viewed; v != nil && v.session == m.viewedSessionID() {
		return slices.DeleteFunc(strings.Split(v.flags[key], "\n"), func(r string) bool { return r == "" })
	}
	return own
}
