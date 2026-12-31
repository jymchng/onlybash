package config

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

// Restrictions of a settings file written for Claude Code (card #393). One
// that OnlyBash has no equal for is said when a conversation starts, with
// what to use instead: a person who set it relies on it.

// limitAdvice are Claude Code's restrictions that do nothing here, and what
// does.
var limitAdvice = map[string]string{
	"requiredMaximumVersion": "Install the version that you allow",
}

const (
	strictHostsKey    = "sandbox.network.strictAllowlist"
	managedDomainsKey = "sandbox.network.allowManagedDomainsOnly"
	managedExcludeKey = "sandbox.allowManagedExcludedCommandsOnly"
	defaultModeKey    = "permissions.defaultMode"
	minimumKey        = "requiredMinimumVersion"
	overrideKey       = "skillOverrides."
)

// misread are the restrictions that do nothing because of how they are
// written.
func (s *Settings) misread() (keys []string) {
	servers := func(key string, rules []mcp.Rule) {
		for i := range rules {
			if rules[i].Bad() {
				keys = append(keys, key+"["+strconv.Itoa(i)+"]")
			}
		}
	}
	servers("deniedMcpServers", s.DeniedMcpServers)
	if s.AllowedMcpServers != nil {
		servers("allowedMcpServers", *s.AllowedMcpServers)
	}
	level := func(key, v string) {
		if v != "" && !slices.Contains(EffortLevels, v) {
			keys = append(keys, key)
		}
	}
	level("maxEffortLevel", s.MaxEffortLevel)
	if p := s.Permissions; p != nil {
		for key, v := range map[string]string{"disableBypassPermissionsMode": p.DisableBypassPermissionsMode, "disableAutoMode": p.DisableAutoMode} {
			if v != "" && v != lockWord {
				keys = append(keys, "permissions."+key)
			}
		}
		if _, ok := core.ParsePermissionMode(p.DefaultMode); !ok {
			keys = append(keys, defaultModeKey)
		}
	}
	_, unknown := locked(s.StrictPluginOnlyCustomization)
	for _, name := range unknown {
		keys = append(keys, "strictPluginOnlyCustomization "+name)
	}
	for name, mode := range s.SkillOverrides {
		if !knownOverride(mode) {
			keys = append(keys, overrideKey+name)
		}
	}
	for name, h := range s.RemoteHosts {
		if h.MaxSessions < 0 {
			keys = append(keys, "remoteHosts."+name+".maxSessions")
		}
	}
	for name, m := range s.ModelSettings {
		level("modelSettings."+name+".maxEffortLevel", m.MaxEffortLevel)
	}
	return keys
}

// isVersion reports whether v is a version with three numbers, as
// update.Newer reads it.
func isVersion(v string) bool {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	return len(parts) == 3 && !slices.ContainsFunc(parts, func(p string) bool {
		n, err := strconv.Atoi(p)
		return err != nil || n < 0
	})
}

// managedOnly are the restrictions in s that count in the managed settings
// alone.
func (s *Settings) managedOnly() (keys []string) {
	for _, k := range []struct {
		key string
		set bool
	}{
		{"deniedModels", len(s.DeniedModels) > 0}, {"requiredMinimumVersion", s.RequiredMinimumVersion != ""}, {"claudeMd", s.ClaudeMd != ""},
		{"strictPluginOnlyCustomization", len(s.StrictPluginOnlyCustomization) > 0 && restricts(s.StrictPluginOnlyCustomization)},
		{"allowManagedMcpServersOnly", s.AllowManagedMcpServersOnly}, {"allowManagedPermissionRulesOnly", s.AllowManagedPermissionRulesOnly},
		{"strictKnownMarketplaces", s.StrictKnownMarketplaces != nil}, {"blockedMarketplaces", len(s.BlockedMarketplaces) > 0},
		{"channelsEnabled", s.ChannelsEnabled != nil && !*s.ChannelsEnabled}, {"allowedChannelPlugins", s.AllowedChannelPlugins != nil},
		{managedDomainsKey, s.Sandbox != nil && s.Sandbox.Network.AllowManagedDomainsOnly},
		{managedExcludeKey, s.Sandbox != nil && s.Sandbox.AllowManagedExcludedCommandsOnly},
	} {
		if k.set {
			keys = append(keys, k.key)
		}
	}
	return keys
}

// restricts reports whether a value asks for something.
func restricts(v json.RawMessage) bool {
	return !slices.Contains([]string{"false", "null", `""`, "[]"}, string(v))
}

// ownSandbox turns Claude Code's sandbox object, when it is enabled, into
// OnlyBash's; nil when it is not. As there, commands run without a sandbox
// where there is none, unless failIfUnavailable is set; implied says that nobody
// wrote so (see MayBeMissing), or that nobody wrote "off". Of one that is not enabled the keys of the network
// stay when they close it, and the commands that leave it: they count when the sandbox is turned on elsewhere.
func ownSandbox(v json.RawMessage) (own json.RawMessage, implied bool) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(v, &obj) != nil {
		return nil, false
	}
	var network struct{ StrictAllowlist, AllowManagedDomainsOnly bool }
	_ = json.Unmarshal(obj["network"], &network)
	if string(obj["enabled"]) != "true" {
		keep := map[string]any{"mode": sandboxOff}
		if network.StrictAllowlist || network.AllowManagedDomainsOnly {
			keep["network"] = obj["network"]
		}
		for _, k := range []string{"excludedCommands", "allowManagedExcludedCommandsOnly"} {
			if obj[k] != nil {
				keep[k] = obj[k]
			}
		}
		if len(keep) == 1 {
			return nil, false
		}
		out, _ := json.Marshal(keep)
		return out, obj["enabled"] == nil
	}
	delete(obj, "enabled")
	obj["mode"] = json.RawMessage(`"` + sandboxWorkspaceWrite + `"`)
	if v := obj["failIfUnavailable"]; v == nil || string(v) == "null" {
		implied = true
		obj["failIfUnavailable"] = json.RawMessage("false")
	}
	for _, n := range [][2]string{{"allowUnsandboxedCommands", "allowUnsandboxed"}, {"autoAllowBashIfSandboxed", "autoAllow"}} {
		if on, ok := obj[n[0]]; ok {
			delete(obj, n[0])
			obj[n[1]] = on
		}
	}
	out, _ := json.Marshal(obj)
	return out, implied
}

// asEnabled is s in the words that ownSandbox reads, for a sandbox that has
// an implied FailIfUnavailable: written as false it would be the person's.
func (s *SandboxSettings) asEnabled() (map[string]json.RawMessage, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, err
	}
	delete(obj, "mode")
	delete(obj, "failIfUnavailable")
	obj["enabled"] = json.RawMessage("true")
	return obj, nil
}

// fit makes Claude Code's paths ones this sandbox takes, and returns those
// that it cannot.
func (s *SandboxSettings) fit() (not []string) {
	f := &s.Filesystem
	for i, list := range []*[]string{&f.AllowWrite, &f.DenyWrite, &f.DenyRead, &f.AllowRead} {
		var keep []string
		for _, p := range *list {
			p = fitPath(p)
			if p != "~" && !strings.HasPrefix(p, "~/") && !filepath.IsAbs(p) || strings.ContainsAny(p, "*?[") || i == 0 && filepath.Clean(p) == "/" {
				not = append(not, "sandbox.filesystem "+p)
			} else {
				keep = append(keep, p)
			}
		}
		*list = keep
	}
	for _, list := range []*[]string{&s.Network.AllowedDomains, &s.Network.DeniedDomains} {
		*list = slices.DeleteFunc(*list, func(e string) bool {
			_, _, _, ok := hostEntry(e)
			if !ok {
				not = append(not, "sandbox.network "+e)
			}
			return !ok
		})
	}
	return append(not, s.Credentials.fit()...)
}

// Limits says, for each settings file that counts, which restrictions in it
// do nothing, and the same for --settings; only for that one when files is
// false. sources are as for PermissionRules.
func Limits(files bool, sources []string) (out []string) {
	paths := []string{""} // stands for the managed file
	if files {
		paths = SettingsPaths()
	}
	for _, path := range withFlag(paths, nil) {
		if path == "" {
			continue
		}
		s, err := readLayerOr(path, nil, readKnown)
		source := SourceProject
		switch {
		case path == ManagedSettingsPath():
			source = ""
		case path == FlagPath:
			source = FlagPath
		case path == SettingsPath():
			source = SourceUser
		case filepath.Base(path) == LocalSettingsFile:
			source = SourceLocal
		}
		if err != nil || source != "" && source != FlagPath && len(sources) > 0 && !slices.Contains(sources, source) {
			continue
		}
		if source != "" {
			s.limits = append(s.limits, s.managedOnly()...)
			if (source == SourceProject || source == SourceLocal) && s.Sandbox != nil && s.Sandbox.Network.StrictAllowlist {
				s.limits = append(s.limits, strictHostsKey)
			}
		} else if s.RequiredMinimumVersion != "" && !isVersion(s.RequiredMinimumVersion) {
			s.limits = append(s.limits, minimumKey)
		}
		for _, r := range s.repairs {
			out = append(out, r.key+" in "+path+" has a value that cannot be read. "+r.effect)
		}
		sort.Strings(s.limits)
		for _, k := range s.limits {
			advice := limitAdvice[k]
			switch {
			case k == defaultModeKey:
				if source != SourceProject { // there it never counts
					out = append(out, k+" in "+path+" is no permission mode. It counts as manual, or as the mode of an earlier file when that is stricter. The modes are auto, default, acceptEdits, plan, dontAsk and bypassPermissions")
				}
				continue
			case strings.HasSuffix(k, "disableAutoMode"), strings.HasSuffix(k, "disableBypassPermissionsMode"):
				advice = `Its only value is the text "` + lockWord + `"`
			case strings.HasPrefix(k, overrideKey):
				advice = "It is one of on, " + strings.Join(skills.Modes[1:], ", ")
			case strings.HasPrefix(k, "remoteHosts."):
				advice = "It is a number of 1 or more"
			case k == minimumKey && source == "":
				advice = "It is a version such as 1.2.3"
			case k == strictHostsKey:
				advice = "It counts in your own and the managed settings only: " + SettingsPath()
			case k == managedDomainsKey, k == managedExcludeKey:
				advice = "It counts in the managed settings only: " + ManagedSettingsPath()
			case strings.HasPrefix(k, "sandbox.credentials."):
				if strings.HasSuffix(k, ": mask") {
					out = append(out, strings.TrimSuffix(k, ": mask")+" in "+path+" is hidden, not masked: OnlyBash has no proxy that puts the real value into requests")
					continue
				}
				advice = "An entry has a path that is absolute or starts with ~/, or the name of a variable, and the mode deny"
			case strings.HasPrefix(k, "sandbox."):
				advice = "Hosts go in sandbox.network.allowedDomains, as example.com or *.example.com; paths are absolute or start with ~/"
			case strings.HasSuffix(k, "axEffortLevel"):
				advice = "It is one of " + strings.Join(EffortLevels, ", ")
			case strings.HasPrefix(k, "strictPluginOnlyCustomization "):
				advice = "It locks " + strings.Join(locks, ", ")
			case strings.HasSuffix(k, "]"):
				advice = "An entry has one of serverName, serverCommand (a list) and serverUrl, and nothing else"
			case advice == "":
				advice = "It counts in the managed settings only: " + ManagedSettingsPath()
			}
			out = append(out, k+" in "+path+" has no effect in OnlyBash. "+advice)
		}
	}
	return out
}

// MinimumVersion is the managed settings' requiredMinimumVersion.
func MinimumVersion() string {
	s, err := readKnown(ManagedSettingsPath())
	if err != nil {
		return "" // whatever starts says what is wrong with the file
	}
	return s.RequiredMinimumVersion
}

// BundledSkillsOff reports disableBundledSkills: true in any settings file
// turns the skills that come with OnlyBash off. So does a file that cannot be
// read.
func BundledSkillsOff(projectDir string, flag ...*Settings) bool {
	paths := []string{SettingsPath(), ManagedSettingsPath()}
	if projectDir != "" {
		shared, local := projectSettingsPaths(projectDir)
		paths = append(paths, shared, local)
	}
	for _, p := range withFlag(paths, flag) {
		if s, err := readLayerOr(p, flag, readKnown); err != nil || s.DisableBundledSkills {
			return true
		}
	}
	return false
}

// ManagedOnly is what the managed settings say, nothing when they say
// nothing or cannot be read.
func ManagedOnly() *Settings {
	s, err := readKnown(ManagedSettingsPath())
	if err != nil {
		return &Settings{}
	}
	return s
}
