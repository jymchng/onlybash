package config

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/termtext"
)

// --settings is a settings layer for one conversation: over the settings
// files, under the managed one. The terminal reads it as its own (UseFlag).
// The daemon serves many conversations, so each task carries its layer
// (TaskFlag, ParseTaskFlag) and the functions here that read settings for a
// run take it as their last argument.

// FlagPath stands for the file name of the --settings layer.
const FlagPath = "--settings"

type flagUse int

const (
	flagTask   flagUse = iota + 1 // the daemon reads it for each run
	flagClient                    // the terminal reads it, or sends it another way
	flagDaemon                    // shared by all conversations: refused, not ignored
	flagNote                      // says nothing to OnlyBash
)

// flagUses says for every key of Settings who reads it from --settings.
// TestEveryKeyOfTheSettingsFlag fails for a key that is missing here.
var flagUses = map[string]flagUse{
	"permissions": flagTask, "autoMode": flagTask, "sandbox": flagTask, "sandboxNetwork": flagTask,
	"webTools": flagTask, "webSearch": flagTask, "projectWorkspace": flagTask, "subagentWorktrees": flagTask, "worktree": flagTask, "spawnSessions": flagTask,
	"disableSkillShellExecution": flagTask, "disableWorkflows": flagTask, "enableWorkflows": flagTask, "alwaysThinkingEnabled": flagTask, "showThinkingSummaries": flagTask, "workflowSizeGuideline": flagTask, "agentDefinitions": flagTask, "agentModels": flagTask,
	"notifySpawner": flagTask, "backgroundWake": flagTask, "backgroundWakeLimit": flagTask, "fileSnapshots": flagTask,
	"autoCompact": flagTask, "autoCompactTokens": flagTask, "compactMethod": flagTask, "compactKeepTokens": flagTask,
	"autoMemoryEnabled": flagTask, "autoMemoryDirectory": flagTask, "instructionIndex": flagTask,
	"maxOutputTokens": flagTask, "promptCaching": flagTask, "promptCacheTTL": flagTask, "repeatCallNotice": flagTask,
	"enableAllProjectMcpServers": flagTask, "enabledMcpjsonServers": flagTask, "disabledMcpjsonServers": flagTask, "disabledMcpServers": flagTask,
	"allowedMcpServers": flagTask, "deniedMcpServers": flagTask, "maxEffortLevel": flagTask, "modelSettings": flagTask,
	"skillOverrides": flagTask, "availableModels": flagTask, "fallbackModel": flagTask, "disableAllHooks": flagTask,
	"defaultSessionBudgetUsd": flagTask, "outputStyle": flagTask, "agent": flagTask, "disableBundledSkills": flagTask,
	"language": flagTask, "attribution": flagTask, "includeCoAuthoredBy": flagTask, "claudeMdExcludes": flagTask, "bashOutputMaxChars": flagTask, "useAutoModeDuringPlan": flagTask, "bashEditDiffEnabled": flagTask,
	"env": flagTask, "hooks": flagTask, // see PersonalKeys

	"provider": flagClient, "model": flagClient, "mode": flagClient, "effortLevel": flagClient,
	"theme": flagClient, "statusLine": flagClient, "preferredNotifChannel": flagClient, "editorMode": flagClient, "askUserQuestionTimeout": flagClient,
	"vimInsertModeRemaps": flagClient, "mcpServers": flagClient, "axScreenReader": flagClient, "prefersReducedMotion": flagClient,
	"localModelDetection": flagClient, "companyAnnouncements": flagClient, "respectGitignore": flagClient, "copyFullResponse": flagClient, "copyOnSelect": flagClient, "fileSuggestion": flagClient,
	"spinnerVerbs": flagClient, "spinnerTipsEnabled": flagClient, "spinnerTipsOverride": flagClient, "footerLinksRegexes": flagClient, "spellcheck": flagClient, "externalEditorContext": flagClient, "idleCompaction": flagClient, "showTurnDuration": flagClient,
	"interfaceLanguage": flagClient, "timeFormat": flagClient, "timeZone": flagClient, "terminalProgressBarEnabled": flagClient, "terminalTitleFromRename": flagClient, "showNotificationPreviews": flagClient, "emojiCompletionEnabled": flagClient, "respondToBashCommands": flagClient, "defaultShell": flagClient, "showClearContextOnPlanAccept": flagClient,
	"viewMode": flagClient, "verbose": flagClient, "autoScrollEnabled": flagClient, "wheelScrollAccelerationEnabled": flagClient, "maxProseWidth": flagClient,
	"syntaxHighlightingDisabled": flagClient, "promptSuggestionEnabled": flagClient, "awaySummaryEnabled": flagClient, "autoContinueAtUsageLimit": flagClient,
	"ultracode": flagClient, "workflowKeywordTriggerEnabled": flagClient,

	"server": flagDaemon, "apiToken": flagDaemon, "providers": flagDaemon, "apiAddr": flagDaemon,
	"dataDir": flagDaemon, "executor": flagDaemon, "sandboxImage": flagDaemon, "remoteHosts": flagDaemon,
	"acceptRemoteSpawn": flagDaemon, "fabric": flagDaemon, "transport": flagDaemon, "natsUrl": flagDaemon, "dbUrl": flagDaemon,
	"logLevel": flagDaemon, "logFormat": flagDaemon, "daemonIdleMinutes": flagDaemon, "daemonAutoUpgrade": flagDaemon,
	"agentRetentionDays": flagDaemon, "cleanupPeriodDays": flagDaemon, "goalFlow": flagDaemon, "modelPricing": flagDaemon,
	"apiKeyHelper": flagDaemon, "customHeadersHelper": flagDaemon, "gcpAuthRefresh": flagDaemon, "awsAuthRefresh": flagDaemon, "awsCredentialExport": flagDaemon, "enabledPlugins": flagDaemon, "pluginConfigs": flagDaemon, "extraKnownMarketplaces": flagDaemon,
	"allowManagedHooksOnly": flagDaemon, "enableHooks": flagDaemon, "allowedHttpHookUrls": flagDaemon, "httpHookAllowedEnvVars": flagDaemon, "budgetExceededCommand": flagDaemon, "disableWebUI": flagDaemon, "webUINewConversations": flagDaemon,

	"$comment": flagNote, "$schema": flagNote, "autoUpdatesChannel": flagNote, "minimumVersion": flagNote, // of `onlybash update`
	"deniedModels": flagNote, "requiredMinimumVersion": flagNote, "claudeMd": flagNote, "allowManagedMcpServersOnly": flagNote,
	"allowManagedPermissionRulesOnly": flagNote, "strictPluginOnlyCustomization": flagNote, "strictKnownMarketplaces": flagNote, "blockedMarketplaces": flagNote, "channelsEnabled": flagNote, "allowedChannelPlugins": flagNote, // managed settings only
}

var ownFlag atomic.Pointer[Settings]

// UseFlag makes s the --settings layer of this process.
func UseFlag(s *Settings) { ownFlag.Store(s.underManagedEnv()) }

// FlagInUse is the --settings layer of this process, nil for none.
func FlagInUse() *Settings { return ownFlag.Load() }

//go:noinline
func flagLayer(flag []*Settings) *Settings {
	if len(flag) > 0 && flag[0] != nil {
		return flag[0]
	}
	return ownFlag.Load()
}

// withFlag puts the flag's layer under the managed file, the last of paths.
func withFlag(paths []string, flag []*Settings) []string {
	if flagLayer(flag) == nil {
		return paths
	}
	return slices.Insert(slices.Clone(paths), len(paths)-1, FlagPath)
}

//go:noinline
func readLayerOr(path string, flag []*Settings, read func(string) (*Settings, error)) (*Settings, error) {
	if path == FlagPath {
		s := *flagLayer(flag)
		s.Env = nil // for what the conversation starts, never for this process
		return &s, nil
	}
	return read(path)
}

// eachKey calls f with every key of Settings and its field in s.
func (s *Settings) eachKey(f func(key string, v reflect.Value)) {
	v := reflect.ValueOf(s).Elem()
	for i := range v.NumField() {
		if key, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ","); key != "" && key != "-" {
			f(key, v.Field(i))
		}
	}
}

// FlagProblem says why flag cannot be used as --settings: a key that all
// conversations share and that says something else than the files, or a
// sandbox looser than the person's own. flag must not be in use yet.
func FlagProblem(flag *Settings) error {
	now, err := LoadSettings()
	if err != nil {
		return err
	}
	next, err := LoadSettings(flag)
	if err != nil {
		return err
	}
	same := map[string]bool{}
	note := func(a, b *Settings) {
		theirs := map[string]any{}
		b.eachKey(func(key string, v reflect.Value) { theirs[key] = v.Interface() })
		a.eachKey(func(key string, v reflect.Value) {
			same[key] = same[key] || reflect.DeepEqual(v.Interface(), theirs[key])
		})
	}
	for _, p := range SettingsPaths() { // a copy of a settings file is fine
		if s, err := readKnown(p); err == nil {
			note(flag, s)
		}
	}
	merged := map[string]bool{}
	theirs := map[string]any{}
	now.eachKey(func(key string, v reflect.Value) { theirs[key] = v.Interface() })
	next.eachKey(func(key string, v reflect.Value) { merged[key] = reflect.DeepEqual(v.Interface(), theirs[key]) })

	var shared []string
	flag.eachKey(func(key string, v reflect.Value) {
		if flagUses[key] != flagDaemon || v.IsZero() || same[key] {
			return
		}
		// Hook keys are kept per file, so merged says nothing about them.
		if merged[key] && !slices.Contains([]string{"enableHooks", "allowManagedHooksOnly", "allowedHttpHookUrls", "httpHookAllowedEnvVars"}, key) {
			return
		}
		shared = append(shared, key)
	})
	if len(shared) > 0 {
		return errs.Errorf("--settings cannot change %s for one conversation: put it in %s", strings.Join(shared, ", "), SettingsPath())
	}
	var own []string
	for _, name := range slices.Sorted(maps.Keys(flag.Env)) {
		if ownVariable(name) && now.Env[name] != flag.Env[name] {
			own = append(own, name)
		}
	}
	if len(own) > 0 {
		return errs.Errorf("--settings cannot change %s in env for one conversation, because OnlyBash reads it itself: put it in %s", termtext.Printable(strings.Join(own, ", ")), SettingsPath())
	}
	if flag.SandboxNetwork != nil && *flag.SandboxNetwork && !now.SandboxNetworkOn() {
		return errs.Errorf("--settings cannot turn sandboxNetwork on, only off: put it in %s", SettingsPath())
	}
	if flag.Sandbox != nil {
		if bad := flag.Sandbox.check(); len(bad) > 0 {
			return errs.Errorf("invalid --settings: %w", errors.Join(bad...))
		}
		own, err := SandboxSettingIn([]string{"."})
		if err != nil {
			return err
		}
		if own.looserThan(flag.Sandbox) {
			return errs.Errorf("--settings can make the sandbox stricter, not looser: your own settings have sandbox.mode %s", own.ModeName())
		}
	}
	return nil
}

// ownVariable reports whether OnlyBash or its daemon reads the environment
// variable name, so that it cannot differ in one conversation, or whether it
// is no name at all.
func ownVariable(name string) bool {
	up := strings.ToUpper(name)
	return name == "" || strings.ContainsAny(name, "=\x00") || pathEnv[up] || strings.HasPrefix(up, "ONLYBASH_") ||
		strings.HasPrefix(up, "CLAUDE_CODE_") || slices.Contains(envvar.Names(), up)
}

// PersonalKeys are the keys in a task's --settings that only a person at a
// terminal or a script of theirs can give: they start programs, or change
// what the allowed ones do.
func PersonalKeys(raw string) []string {
	var keys []string
	if s, _ := ParseTaskFlag(raw, false); s != nil {
		if len(s.Env) > 0 {
			keys = append(keys, "env")
		}
		if len(s.Hooks) > 0 {
			keys = append(keys, "hooks")
		}
	}
	return keys
}

// TaskFlag is the part of a --settings layer that a run reads, as JSON for
// the task; "" when there is none.
func (s *Settings) TaskFlag() (string, error) {
	out := map[string]any{}
	var wrong error
	s.eachKey(func(key string, v reflect.Value) {
		switch {
		case flagUses[key] != flagTask || v.IsZero():
		case key == "env": // what is left is as in the files: see FlagProblem
			env := maps.Clone(s.Env)
			maps.DeleteFunc(env, func(name, _ string) bool { return ownVariable(name) })
			out[key] = env
		case key == "sandbox" && s.Sandbox.implied && s.Sandbox.On():
			out[key], wrong = s.Sandbox.asEnabled()
		default:
			out[key] = v.Interface()
		}
	})
	if wrong != nil {
		return "", errs.Errorf("--settings: %w", wrong)
	}
	if len(out) == 0 {
		return "", nil
	}
	data, err := json.Marshal(out)
	if err != nil {
		return "", errs.Errorf("--settings: %w", err)
	}
	return string(data), nil
}

// ParseTaskFlag reads what TaskFlag wrote; nil for "". shared is a server
// whose callers are not its owner: there only permissions count.
func ParseTaskFlag(raw string, shared bool) (*Settings, error) {
	if raw == "" {
		return nil, nil
	}
	var s Settings
	if err := decodeSettings([]byte(raw), &s); err != nil {
		return nil, errs.Errorf("invalid --settings: %w", err)
	}
	var not []string
	s.eachKey(func(key string, v reflect.Value) {
		if !v.IsZero() && (flagUses[key] != flagTask || shared && key != "permissions") {
			not = append(not, key)
		}
	})
	if len(not) > 0 {
		return nil, errs.Errorf("--settings: this server does not take %s from a conversation", strings.Join(not, ", "))
	}
	for name := range s.Env {
		if ownVariable(name) {
			return nil, errs.Errorf("--settings: env cannot change %s for one conversation", termtext.Printable(name))
		}
	}
	if s.Sandbox != nil {
		if bad := s.Sandbox.check(); len(bad) > 0 {
			return nil, errs.Errorf("invalid --settings: %w", errors.Join(bad...))
		}
	}
	return s.underManagedEnv(), nil
}

// looserThan reports whether want asks for something s, the person's
// sandbox, does not allow.
func (s *SandboxSettings) looserThan(want *SandboxSettings) bool {
	if !s.On() {
		return false
	}
	off := func(p *bool) bool { return p != nil && !*p }
	return (want.On() || !want.implied) && want.Mode != "" && modeRank(want.Mode) < modeRank(s.Mode) ||
		want.Backend != "" && want.Backend != "auto" && want.Backend != s.Backend ||
		s.ProtectGit == "all" && want.ProtectGit == "hooks" ||
		off(s.AllowUnsandboxed) && want.AllowUnsandboxed != nil && *want.AllowUnsandboxed ||
		!s.AutoAllowed() && want.AutoAllow != nil && *want.AutoAllow ||
		s.HidesLogins() && !want.HidesLogins() ||
		slices.ContainsFunc(want.Network.AllowedDomains, func(h string) bool { return !slices.Contains(s.Network.AllowedDomains, h) }) ||
		slices.ContainsFunc(want.ExcludedCommands, func(p string) bool { return !slices.Contains(s.ExcludedCommands, p) }) ||
		slices.ContainsFunc(want.Filesystem.AllowRead, func(p string) bool { return !slices.Contains(s.Filesystem.AllowRead, p) }) ||
		slices.ContainsFunc(want.Filesystem.AllowWrite, func(p string) bool { return !slices.Contains(s.Filesystem.AllowWrite, p) })
}

// tightened is the person's sandbox s with the flag's f: whatever is
// stricter in either. Of one that is off, what it refuses still counts, and
// the folders it lets commands write to when f names none.
func (s *SandboxSettings) tightened(f *SandboxSettings) *SandboxSettings {
	if s == nil {
		return f
	}
	if !s.On() {
		out, no := *f, false
		if s.ProtectGit == "all" {
			out.ProtectGit = s.ProtectGit
		}
		if s.AllowUnsandboxed != nil && !*s.AllowUnsandboxed {
			out.AllowUnsandboxed = &no
		}
		if s.AutoAllow != nil && !*s.AutoAllow {
			out.AutoAllow = &no
		}
		if s.FailIfUnavailable != nil && *s.FailIfUnavailable {
			out.FailIfUnavailable = s.FailIfUnavailable
		}
		if len(f.ExcludedCommands) == 0 {
			out.ExcludedCommands = s.ExcludedCommands
		}
		if len(f.Filesystem.AllowWrite) == 0 {
			out.Filesystem.AllowWrite = s.Filesystem.AllowWrite
		}
		out.Filesystem.DenyWrite = appendNew(slices.Clone(f.Filesystem.DenyWrite), s.Filesystem.DenyWrite...)
		out.Filesystem.DenyRead = appendNew(slices.Clone(f.Filesystem.DenyRead), s.Filesystem.DenyRead...)
		out.hides(f, s)
		out.opens(f, s)
		out.Network.AllowedDomains = appendNew(slices.Clone(f.Network.AllowedDomains), s.Network.AllowedDomains...)
		out.Network.DeniedDomains = appendNew(slices.Clone(f.Network.DeniedDomains), s.Network.DeniedDomains...)
		out.Network.closeAs(&f.Network, &s.Network)
		return &out
	}
	out := *s
	out.Network.closeAs(&f.Network, &s.Network)
	if modeRank(f.Mode) > modeRank(out.Mode) {
		out.Mode = f.Mode
	}
	if f.ProtectGit == "all" {
		out.ProtectGit = f.ProtectGit
	}
	out.requiredBy(s, f)
	no := false
	if f.AllowUnsandboxed != nil && !*f.AllowUnsandboxed {
		out.AllowUnsandboxed = &no
	}
	if f.AutoAllow != nil && !*f.AutoAllow {
		out.AutoAllow = &no
	}
	out.Filesystem.DenyWrite = appendNew(slices.Clone(s.Filesystem.DenyWrite), f.Filesystem.DenyWrite...)
	out.Filesystem.DenyRead = appendNew(slices.Clone(s.Filesystem.DenyRead), f.Filesystem.DenyRead...)
	out.Network.DeniedDomains = appendNew(slices.Clone(s.Network.DeniedDomains), f.Network.DeniedDomains...)
	out.hides(s, f)
	if f.Credentials.Preset == presetStandard {
		out.Credentials.Preset = presetStandard
	}
	return &out
}

// readFlagArg is the text of a --settings value: JSON, or a file's content.
func readFlagArg(arg string) ([]byte, error) {
	data := []byte(strings.TrimSpace(arg))
	if len(data) > 0 && data[0] == '{' {
		return data, nil
	}
	b, err := os.ReadFile(arg)
	if err != nil {
		return nil, errs.Errorf("settings file not found: %s", arg)
	}
	return b, nil
}

// FlagModels are the models /model may offer under this process's own
// --settings; the server has applied the files' availableModels.
func FlagModels(models []string) []string {
	if f := ownFlag.Load(); f != nil {
		return AllowedModels(f.AvailableModels, models)
	}
	return models
}

// DropFlagStyle takes outputStyle out of this process's own --settings, for
// a style chosen since, and returns what tasks carry from then on.
func DropFlagStyle() (string, error) {
	f := ownFlag.Load()
	if f == nil {
		return "", nil
	}
	next := *f
	next.OutputStyle = ""
	ownFlag.Store(&next)
	return next.TaskFlag()
}

// FlagSettings is this process's own --settings layer, nil for none.
func FlagSettings() *Settings { return ownFlag.Load() }

// FlagRules are the permission rules of this process's own --settings.
func FlagRules() []PermissionRule {
	return slices.DeleteFunc(PermissionRules("", []string{"none"}), func(r PermissionRule) bool { return r.Scope != ScopeFlag })
}
