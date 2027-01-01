package config

// Settings files a repository can bring along. Such a file only narrows:
// narrowed lists what it may set, and everything else is dropped and
// reported (Settings.Dropped). A settings.local.json outside a repository is
// treated the same until the person trusts its folder (folder_trust.go).
// The list is an allow-list on purpose: a new setting stays the person's
// own until it is added there.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Dropped names the keys of one committed settings file that are not used.
type Dropped struct {
	Path string
	Keys []string // dotted, e.g. "env.PATH"; never values
	why  string   // for a file that is not obviously the repository's

	unknown []unknownKey // Keys, when this version does not know them
}

// Has reports whether key, or a part of it, is not used.
func (d Dropped) Has(key string) bool {
	return d.covers(key) || slices.ContainsFunc(d.Keys, func(k string) bool { return strings.HasPrefix(k, key+".") })
}

// covers reports whether all of key is not used.
//
//go:noinline
func (d Dropped) covers(key string) bool {
	return slices.ContainsFunc(d.Keys, func(k string) bool { return k == key || strings.HasPrefix(key, k+".") })
}

// userOnlyKeys do not count in any project file, the person's own included.
var userOnlyKeys = map[string]bool{"remoteHosts": true, "fabric": true, "sandbox": true, "agentDefinitions": true, "agentModels": true, "vimInsertModeRemaps": true, "cleanupPeriodDays": true, "budgetExceededCommand": true, "customHeadersHelper": true, "axScreenReader": true, "autoMode": true, "footerLinksRegexes": true, "spellcheck": true, "externalEditorContext": true, "interfaceLanguage": true}

// String is the warning for a person. Names come from the repository, so
// they are quoted when they hold anything unusual.
func (d Dropped) String() string { return d.StringIn(asIs) }

// StringIn is String with each of its formats passed through say, which may
// translate them.
func (d Dropped) StringIn(say func(string) string) string {
	const most = 50
	if len(d.unknown) > 0 {
		return fmt.Sprintf(say("settings %s: not known to this version of OnlyBash, so not used: %s. The rest of the file applies"), plain(d.Path), unknownList(d.unknown, most, say))
	}
	var keys []string
	for i, k := range d.Keys {
		if i == most {
			keys = append(keys, fmt.Sprintf(say("and %d more"), len(d.Keys)-most))
			break
		}
		if userOnlyKeys[k] {
			k += say(" (user settings only)")
		} else {
			k = plain(k)
		}
		keys = append(keys, k)
	}
	if d.Untrusted() {
		return fmt.Sprintf(say("settings %s: not used: %s. Reason: %s. To look at them and use them, run: %s"),
			plain(d.Path), strings.Join(keys, ", "), termtext.Printable(say(d.why)), TrustCommand(folderOf(d.Path)))
	}
	where := fmt.Sprintf(say("%s (not committed) or %s"), filepath.Join(ProjectDir, LocalSettingsFile), SettingsPath())
	why := say("a repository cannot set them")
	if d.why != "" {
		where, why = SettingsPath(), say(d.why)
	}
	return fmt.Sprintf(say("settings %s: not used: %s. Reason: %s. To use them, put them in %s"), plain(d.Path), strings.Join(keys, ", "), why, where)
}

// plain is s, quoted when it holds a character that could disturb a terminal.
func plain(s string) string {
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	if strings.ContainsFunc(s, func(r rune) bool { return !strconv.IsPrint(r) }) {
		return strconv.Quote(s)
	}
	return s
}

// DroppedSettings is what the settings files of the working directory's
// project ask for and do not get.
func DroppedSettings() []Dropped {
	st, err := LoadSettings()
	if err != nil {
		return nil // reported where the settings are needed
	}
	return st.Dropped
}

// readLayer reads a settings file as the layer it is: the person's and the
// administrator's in full, a file the repository may have brought narrowed.
// An unknown key is an error in the first two; a repository's file may be
// meant for another version, so there it is only reported (Dropped).
func readLayer(path string) (*Settings, error) {
	s, err := readKnownLayer(path)
	if err == nil && !s.committed {
		err = s.unknownError(path)
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

// readKnownLayer is readLayer for the permission rules of a turn: an unknown
// key is an error in no file, since the rules beside it must still hold.
func readKnownLayer(path string) (*Settings, error) {
	s, err := readKnown(path)
	if err != nil {
		return nil, err
	}
	why := ""
	switch {
	case samePath(path, ManagedSettingsPath()):
		return s, nil
	case samePath(path, SettingsPath()):
		if !homeless() {
			return s, nil
		}
		why = "there is no home folder (is HOME set?), so this is the project's file"
	case filepath.Base(path) == LocalSettingsFile:
		if reflect.DeepEqual(s, &Settings{}) {
			return s, nil
		}
		if why = notOwn(path); why == untrusted {
			why = ""
			if risky := s.risky(); len(risky) > 0 {
				why = distrusted(path, risky)
			}
		}
		if why == "" {
			return s, nil
		}
	}
	out := s.narrowed()
	if s.OutputStyle+s.Agent != "" && TrustedRepository(folderOf(path)) {
		out.OutputStyle, out.Agent = s.OutputStyle, s.Agent
	}
	if s.Worktree != nil && TrustedRepository(folderOf(path)) {
		out.Worktree = s.Worktree
	}
	if (s.Language != "" || s.Attribution != nil || s.IncludeCoAuthoredBy != nil) && TrustedRepository(folderOf(path)) {
		out.Language, out.Attribution, out.IncludeCoAuthoredBy = s.Language, s.Attribution, s.IncludeCoAuthoredBy
	}
	if strings.HasPrefix(why, untrusted) {
		out.MCPServers = nil // one question for the folder, not one per server
	}
	out.committed, out.why = true, why
	out.drop(path, why, droppedKeys(s, out)...)
	if len(s.unknown) > 0 {
		out.Dropped = append(out.Dropped, droppedUnknown(path, s.unknown))
	}
	return out, nil
}

// homeless reports whether the user's folder fell back to one in the working
// directory, which is the project's.
func homeless() bool {
	return os.Getenv("ONLYBASH_HOME") == "" && os.Getenv("ONLYBASH_CONFIG_DIR") == "" && !filepath.IsAbs(Home())
}

// drop records keys of the committed file at path that are not used.
func (s *Settings) drop(path, why string, keys ...string) {
	if len(keys) == 0 {
		return
	}
	for i := range s.Dropped {
		if s.Dropped[i].Path == path && len(s.Dropped[i].unknown) == 0 {
			s.Dropped[i].Keys = appendNew(s.Dropped[i].Keys, keys...)
			return
		}
	}
	s.Dropped = append(s.Dropped, Dropped{Path: path, Keys: keys, why: why})
}

// narrowed is what a committed file may set: names of providers and models
// the person has, looks, and switches in their restrictive direction.
func (s *Settings) narrowed() *Settings {
	off := func(b *bool) *bool {
		if b != nil && *b {
			return nil
		}
		return b
	}
	on := func(b *bool) *bool {
		if b != nil && !*b {
			return nil
		}
		return b
	}
	o := &Settings{
		// Which provider and model, by name. narrowTo drops unknown ones.
		Provider: s.Provider, Model: s.Model, GoalFlow: s.GoalFlow, AvailableModels: s.AvailableModels, DisableBundledSkills: s.DisableBundledSkills, FallbackModel: s.FallbackModel,
		// Harmless either way.
		Theme: s.Theme, EditorMode: s.EditorMode, LogLevel: s.LogLevel, LogFormat: s.LogFormat, SubagentWorktrees: s.SubagentWorktrees, Worktree: s.Worktree.startOnly(),
		FileSnapshots: s.FileSnapshots, AutoCompact: s.AutoCompact, AutoCompactTokens: s.AutoCompactTokens,
		InstructionIndex: s.InstructionIndex, MaxOutputTokens: s.MaxOutputTokens, PromptCaching: s.PromptCaching,
		PromptCacheTTL: s.PromptCacheTTL, RepeatCallNotice: s.RepeatCallNotice,
		CompactMethod: s.CompactMethod, CompactKeepTokens: s.CompactKeepTokens, PreferredNotifChannel: s.PreferredNotifChannel,
		PrefersReducedMotion: s.PrefersReducedMotion, RespectGitignore: s.RespectGitignore, CopyFullResponse: s.CopyFullResponse, CopyOnSelect: s.CopyOnSelect, BashOutputMaxChars: s.BashOutputMaxChars,
		SpinnerVerbs: s.SpinnerVerbs, SpinnerTipsEnabled: s.SpinnerTipsEnabled, SpinnerTipsOverride: s.SpinnerTipsOverride.texts(), ShowTurnDuration: s.ShowTurnDuration, TimeFormat: s.TimeFormat, TimeZone: s.TimeZone,
		TerminalProgressBarEnabled: s.TerminalProgressBarEnabled, TerminalTitleFromRename: s.TerminalTitleFromRename, EmojiCompletionEnabled: s.EmojiCompletionEnabled, ShowClearContextOnPlanAccept: s.ShowClearContextOnPlanAccept, SyntaxHighlightingDisabled: s.SyntaxHighlightingDisabled,
		ViewMode: s.ViewMode, Verbose: s.Verbose, AutoScrollEnabled: s.AutoScrollEnabled, WheelScrollAccelerationEnabled: s.WheelScrollAccelerationEnabled, MaxProseWidth: s.MaxProseWidth,
		EffortLevel: s.EffortLevel, ModelSettings: s.ModelSettings,
		// Compared with the person's by narrowTo.
		Mode: s.Mode, SkillOverrides: s.SkillOverrides,
		// LoadSettings takes only what is lower than the person's.
		BackgroundWake: s.BackgroundWake, BackgroundWakeLimit: s.BackgroundWakeLimit, DefaultSessionBudgetUSD: s.DefaultSessionBudgetUSD,
		// Off is narrower.
		WebTools: off(s.WebTools), ProjectWorkspace: off(s.ProjectWorkspace), SpawnSessions: off(s.SpawnSessions),
		AcceptRemoteSpawn: off(s.AcceptRemoteSpawn), SandboxNetwork: off(s.SandboxNetwork), LocalModelDetection: off(s.LocalModelDetection), AutoMemoryEnabled: off(s.AutoMemoryEnabled),
		EnableAllProjectMcpServers: off(s.EnableAllProjectMcpServers), DisabledMcpjsonServers: s.DisabledMcpjsonServers, DisabledMcpServers: s.DisabledMcpServers,
		PromptSuggestionEnabled: off(s.PromptSuggestionEnabled), AwaySummaryEnabled: off(s.AwaySummaryEnabled), AutoContinueAtUsageLimit: off(s.AutoContinueAtUsageLimit),
		UseAutoModeDuringPlan: off(s.UseAutoModeDuringPlan),
		IdleCompaction:        off(s.IdleCompaction), // it is a request
		// A "!" command that is answered costs a turn.
		RespondToBashCommands:      off(s.RespondToBashCommands),
		BashEditDiffEnabled:        off(s.BashEditDiffEnabled),
		ShowNotificationPreviews:   off(s.ShowNotificationPreviews),
		DisableSkillShellExecution: on(s.DisableSkillShellExecution),
		DisableWorkflows:           on(s.DisableWorkflows),
		// What a repository may not do is spend more (PRD-081).
		EnableWorkflows: off(s.EnableWorkflows), AlwaysThinkingEnabled: off(s.AlwaysThinkingEnabled), ShowThinkingSummaries: s.ShowThinkingSummaries, Ultracode: off(s.Ultracode), WorkflowKeywordTriggerEnabled: off(s.WorkflowKeywordTriggerEnabled), WorkflowSizeGuideline: s.WorkflowSizeGuideline,
		// These wait for an approval (MCPEntries, internal/hooks, plugins.go).
		EnabledPlugins: s.EnabledPlugins, ExtraKnownMarketplaces: s.ExtraKnownMarketplaces,
		MCPServers: s.MCPServers,
		Hooks:      s.Hooks, DisableAllHooks: s.DisableAllHooks, AllowManagedHooksOnly: s.AllowManagedHooksOnly, EnableHooks: s.EnableHooks,
		AllowedHTTPHookURLs: s.AllowedHTTPHookURLs, HTTPHookAllowedEnvVars: s.HTTPHookAllowedEnvVars,

		Comment: s.Comment, Schema: s.Schema, Ignored: s.Ignored, limits: s.limits,
		// Not used from a project; Limits says so.
		DeniedModels: s.DeniedModels, RequiredMinimumVersion: s.RequiredMinimumVersion, ClaudeMd: s.ClaudeMd, StrictPluginOnlyCustomization: s.StrictPluginOnlyCustomization,
		ChannelsEnabled: s.ChannelsEnabled, AllowedChannelPlugins: s.AllowedChannelPlugins,
		AllowManagedMcpServersOnly: s.AllowManagedMcpServersOnly, AllowManagedPermissionRulesOnly: s.AllowManagedPermissionRulesOnly,
		StrictKnownMarketplaces: s.StrictKnownMarketplaces, BlockedMarketplaces: s.BlockedMarketplaces,
		// These only take away (MCPPolicy, EffortSettings.Cap).
		AllowedMcpServers: s.AllowedMcpServers, DeniedMcpServers: s.DeniedMcpServers, MaxEffortLevel: s.MaxEffortLevel,
	}
	if s.NotifySpawner != "turn" {
		o.NotifySpawner = s.NotifySpawner
	}
	if p := s.Permissions; p != nil {
		disable := func(v string) string {
			if v == "disable" {
				return v
			}
			return ""
		}
		o.Permissions = &PermissionSettings{Comment: p.Comment, Ask: p.Ask, Deny: p.Deny, BlockReads: p.BlockReads, BlockWrites: p.BlockWrites,
			DisableBypassPermissionsMode: disable(p.DisableBypassPermissionsMode), DisableAutoMode: disable(p.DisableAutoMode)}
	}
	for k, v := range s.Env {
		if harmlessEnv(k, v) {
			if o.Env == nil {
				o.Env = map[string]string{}
			}
			o.Env[k] = v
		}
	}
	for name, p := range s.Providers {
		// Never where requests go, what they carry, or how a key is found.
		q := ProviderSettings{Model: p.Model, Models: p.Models, DiscoverModels: p.DiscoverModels, Hidden: p.Hidden, Disabled: p.Disabled}
		if !reflect.DeepEqual(q, ProviderSettings{}) {
			if o.Providers == nil {
				o.Providers = map[string]ProviderSettings{}
			}
			o.Providers[name] = q
		}
	}
	return o
}

// narrowTo drops from a committed layer what would widen lower, the layers
// below it, and returns the keys.
func (s *Settings) narrowTo(lower *Settings) []string {
	var keys []string
	if s.Mode != "" && autonomy(s.Mode) > autonomy(lower.Mode) {
		s.Mode = ""
		keys = append(keys, "mode")
	}
	if len(s.AvailableModels) > 0 && len(lower.AvailableModels) > 0 {
		var both []string
		for _, m := range s.AvailableModels {
			if len(AllowedModels(lower.AvailableModels, []string{m})) > 0 {
				both = append(both, m)
			}
		}
		if len(both) < len(s.AvailableModels) {
			s.AvailableModels = both
			keys = append(keys, "availableModels")
		}
	}
	for name := range s.Providers {
		// Not an alias either: an entry of that name would hide the provider.
		if _, ok := lower.Providers[strings.ToLower(name)]; !ok {
			delete(s.Providers, name)
			keys = append(keys, "providers."+name)
		}
	}
	for name, mode := range s.SkillOverrides {
		if !narrowerSkill(mode, lower.SkillOverrides[name]) {
			delete(s.SkillOverrides, name)
			if mode != lower.SkillOverrides[name] {
				keys = append(keys, "skillOverrides."+name)
			}
		}
	}
	slices.Sort(keys)
	return keys
}

// autonomy ranks autonomy modes; unset is the default, autonomous.
//
//go:noinline
func autonomy(mode string) int {
	switch m, _ := core.ParseAutonomyMode(mode); m {
	case core.ModeGuided:
		return 0
	case core.ModeAdaptive:
		return 1
	}
	return 2
}

// narrowerSkill reports whether the override mode hides a skill more than
// the override cur ("" for none) does.
//
//go:noinline
func narrowerSkill(mode, cur string) bool {
	order := []string{"name-only", "user-invocable-only", "off"}
	return slices.Index(order, mode) > slices.Index(order, cur)
}

// harmlessEnvNames are variables that change how common tools report or
// which profile they use, and can neither start a program, load a file nor
// send anything anywhere. OnlyBash itself reads none of them.
var harmlessEnvNames = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`CI TZ LANG LANGUAGE NO_COLOR FORCE_COLOR CLICOLOR CLICOLOR_FORCE COLUMNS
		NODE_ENV RAILS_ENV RACK_ENV APP_ENV FLASK_ENV MIX_ENV GO_ENV ASPNETCORE_ENVIRONMENT DOTNET_ENVIRONMENT
		PYTHONUNBUFFERED PYTHONDONTWRITEBYTECODE PYTHONUTF8 PYTHONIOENCODING PYTHONHASHSEED RUST_BACKTRACE RUST_LOG
		CARGO_TERM_COLOR CGO_ENABLED GOOS GOARCH SOURCE_DATE_EPOCH DOTNET_CLI_TELEMETRY_OPTOUT NEXT_TELEMETRY_DISABLED`) {
		harmlessEnvNames[k] = true
	}
}

var (
	// harmlessEnvPrefixes are names projects give their own variables.
	harmlessEnvPrefixes = lazyregexp.New(`^(APP|PROJECT|VITE|NEXT_PUBLIC|REACT_APP)_[A-Z0-9_]+$`)
	localeEnv           = lazyregexp.New(`^LC_[A-Z]+$`)
)

func harmlessEnv(name, value string) bool {
	if name == "LANG" || name == "LANGUAGE" || localeEnv.MatchString(name) {
		return !strings.ContainsAny(value, `/\`) // a locale can be a path
	}
	if name == "TZ" {
		return !strings.HasPrefix(value, ":") && !strings.HasPrefix(value, "/") && !strings.Contains(value, "..")
	}
	return harmlessEnvNames[name] || harmlessEnvPrefixes.MatchString(name)
}

// droppedKeys names what before has and after has not, dotted.
func droppedKeys(before, after *Settings) []string {
	return slices.Sorted(maps.Keys(droppedValues(before, after)))
}

// droppedValues is what before has and after has not, by dotted key.
func droppedValues(before, after *Settings) map[string]any {
	doc := func(s *Settings) map[string]any {
		var m map[string]any
		if b, err := json.Marshal(s); err == nil {
			_ = json.Unmarshal(b, &m)
		}
		return m
	}
	out := map[string]any{}
	var walk func(prefix string, a, b map[string]any)
	walk = func(prefix string, a, b map[string]any) {
		for k, v := range a {
			if k == "$comment" || reflect.DeepEqual(v, b[k]) {
				continue
			}
			path := prefix + k
			if m, ok := v.(map[string]any); ok && (path == "env" || path == "permissions" || path == "providers" || path == "mcpServers" || path == "skillOverrides" || path == "spinnerTipsOverride" || prefix == "providers.") {
				rest, _ := b[k].(map[string]any)
				walk(path+".", m, rest)
				continue
			}
			out[path] = v
		}
	}
	walk("", doc(before), doc(after))
	return out
}

// A verdict about a settings.local.json is kept briefly: settings are read
// several times a turn. A file that changed is asked about again.
var (
	ownMu    sync.Mutex
	ownCache = map[string]ownResult{}
)

type ownResult struct {
	why  string
	mod  time.Time
	size int64
	at   time.Time
}

const ownTTL = 10 * time.Second

// notOwn says why the settings.local.json at path does not count as the
// person's own, or "" when it does.
func notOwn(path string) string {
	path, err := filepath.Abs(path)
	if err != nil {
		return "its folder is not known"
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "it cannot be read"
	}
	ownMu.Lock()
	defer ownMu.Unlock()
	if r, ok := ownCache[path]; ok && r.mod.Equal(fi.ModTime()) && r.size == fi.Size() && time.Since(r.at) < ownTTL {
		return r.why
	}
	why := askOwn(path)
	ownCache[path] = ownResult{why: why, mod: fi.ModTime(), size: fi.Size(), at: time.Now()}
	return why
}

// isThere reports whether p exists, or that this cannot be told.
func isThere(p string) bool {
	_, err := os.Lstat(p)
	return !errors.Is(err, fs.ErrNotExist)
}

// bareRepository reports whether git would take dir for a bare repository.
func bareRepository(dir string) bool {
	return isThere(filepath.Join(dir, "HEAD")) && isThere(filepath.Join(dir, "objects")) && isThere(filepath.Join(dir, "refs"))
}

// askOwn decides it. Outside version control, and in a folder of which the
// repository around it tracks nothing (a home folder kept in git), nothing
// says whose the file is: the person is asked (untrusted). In a Git work tree
// it is theirs only when git lists it as untracked, so a file, folder
// link or submodule that came with the repository, and a git that is missing
// or fails, all count against it.
func askOwn(path string) string {
	dir := filepath.Dir(path)
	if samePath(dir, Home()) && !homeless() {
		return ""
	}
	const unsure = "it cannot be told whether the file came with the repository"
	project, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if err != nil {
		return unsure
	}
	root := project
	for d := project; ; d = filepath.Dir(d) {
		if isThere(filepath.Join(d, ".git")) {
			root = d
			break
		}
		for _, other := range []string{".hg", ".svn", ".jj"} {
			if isThere(filepath.Join(d, other)) {
				return unsure + " (only git can be asked)"
			}
		}
		if bareRepository(d) {
			// A bare repository, perhaps committed inside another one: git
			// would take its word, and its configuration.
			return unsure
		}
		if filepath.Dir(d) == d {
			return untrusted // no repository
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rel := filepath.ToSlash(filepath.Join(filepath.Base(dir), filepath.Base(path)))
	// The repository's configuration must not name a program to start.
	lsFiles := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.fsmonitor=false", "-c", "safe.bareRepository=explicit", "ls-files", "-z"}, args...)...)
		cmd.Dir = project
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(strings.ToUpper(kv), "GIT_") { // GIT_DIR would ask another repository
				cmd.Env = append(cmd.Env, kv)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_LITERAL_PATHSPECS=1", "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0", "GIT_DISCOVERY_ACROSS_FILESYSTEM=1")
		cmd.WaitDelay = time.Second
		return cmd.Output()
	}
	if root != project {
		tracked, err := lsFiles("--", ".")
		if err != nil {
			return unsure + " (git failed)"
		}
		if len(tracked) == 0 {
			return untrusted
		}
	}
	const tracks = "git tracks this file, so it counts as the repository's (git rm --cached makes it yours)"
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		// Not there (yet): it would be theirs unless the repository has it,
		// or has the folder as a link or a submodule.
		out, err := lsFiles("--", filepath.Base(dir))
		if err != nil {
			return unsure + " (git failed)"
		}
		for _, f := range strings.Split(string(out), "\x00") {
			if f == rel || f == filepath.Base(dir) {
				return tracks
			}
		}
		return ""
	}
	out, err := lsFiles("--others", "--", rel)
	if err != nil {
		return unsure + " (git failed)"
	}
	if !bytes.Equal(out, []byte(rel+"\x00")) {
		return tracks
	}
	return ""
}

// LocalSettingsProblem says why an allow rule written to the
// settings.local.json of projectDir would not count, or "". That the folder
// must be trusted first is left to EditPermissionRule.
func LocalSettingsProblem(projectDir string) string {
	path, err := filepath.Abs(LocalProjectSettingsPath(projectDir))
	if err != nil {
		return err.Error()
	}
	if why := askOwn(path); why != untrusted {
		return why
	}
	return ""
}
