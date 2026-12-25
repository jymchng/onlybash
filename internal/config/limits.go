package config

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Restrictions of a settings file written for Claude Code (card #393). One
// that OnlyBash has no equal for is said when a conversation starts, with
// what to use instead: a person who set it relies on it.

// limitAdvice are Claude Code's restrictions that do nothing here, and what
// does.
var limitAdvice = map[string]string{
	"maxEffortLevel":                  "Set effortLevel, or modelSettings for one model; it can still be raised with /effort",
	"allowedMcpServers":               "Use permissions.deny: mcp__NAME",
	"deniedMcpServers":                "Use permissions.deny: mcp__NAME",
	"allowManagedPermissionRulesOnly": "Put deny rules in the managed settings: they go before every allow rule",
	"strictPluginOnlyCustomization":   "Use allowManagedHooksOnly for hooks and agentDefinitions: false for agent files",
	blockReads:                        "Use permissions.deny: Read(~/FOLDER/**), or the sandbox with sandbox.filesystem.denyRead",
	blockWrites:                       `Use "sandbox": {"mode": "workspace-write"}`,
}

const (
	blockReads  = "permissions.blockReadsOutsideWorkingDirectories"
	blockWrites = "permissions.blockWritesOutsideWorkingDirectories"
)

// restricts reports whether a value asks for something. An empty list of
// allowed servers allows none.
func restricts(key string, v json.RawMessage) bool {
	switch string(v) {
	case "false", "null", `""`, `"max"`:
		return false
	case "[]":
		return key == "allowedMcpServers"
	}
	return true
}

// ownSandbox turns Claude Code's sandbox object, when it is enabled, into
// OnlyBash's; nil when it is not. As there, commands run without a sandbox
// where there is none, unless failIfUnavailable is set.
func ownSandbox(v json.RawMessage) json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal(v, &obj) != nil || string(obj["enabled"]) != "true" {
		return nil
	}
	delete(obj, "enabled")
	obj["mode"] = json.RawMessage(`"` + sandboxWorkspaceWrite + `"`)
	if obj["failIfUnavailable"] == nil {
		obj["failIfUnavailable"] = json.RawMessage("false")
	}
	for _, n := range [][2]string{{"allowUnsandboxedCommands", "allowUnsandboxed"}, {"autoAllowBashIfSandboxed", "autoAllow"}} {
		if on, ok := obj[n[0]]; ok {
			delete(obj, n[0])
			obj[n[1]] = on
		}
	}
	out, _ := json.Marshal(obj)
	return out
}

// fit makes Claude Code's paths ones this sandbox takes, and returns those
// that it cannot.
func (s *SandboxSettings) fit() (not []string) {
	f := &s.Filesystem
	for i, list := range []*[]string{&f.AllowWrite, &f.DenyWrite, &f.DenyRead, &f.AllowRead} {
		var keep []string
		for _, p := range *list {
			p = strings.TrimSuffix(p, "/**")
			if strings.HasPrefix(p, "//") {
				p = p[1:]
			}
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
	return not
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
			if len(s.DeniedModels) > 0 {
				s.limits = append(s.limits, "deniedModels")
			}
			if s.RequiredMinimumVersion != "" {
				s.limits = append(s.limits, "requiredMinimumVersion")
			}
			if s.ClaudeMd != "" {
				s.limits = append(s.limits, "claudeMd")
			}
		}
		sort.Strings(s.limits)
		for _, k := range s.limits {
			advice := limitAdvice[k]
			switch {
			case strings.HasPrefix(k, "sandbox.credentials."):
				advice = "Name files in sandbox.filesystem.denyRead; variables that hold a secret are taken out by themselves"
			case strings.HasPrefix(k, "sandbox."):
				advice = "Hosts go in sandbox.network.allowedDomains, as example.com or *.example.com; paths are absolute or start with ~/"
			case strings.HasPrefix(k, "modelSettings."):
				advice = limitAdvice["maxEffortLevel"]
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
