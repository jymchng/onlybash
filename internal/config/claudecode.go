package config

// Claude Code compatibility: a settings.json written for Claude Code works
// here unchanged. Every Claude Code key is accepted. Those OnlyBash
// implements take effect (some under Claude Code's own name, as aliases of
// an OnlyBash key); the rest are recorded as ignored and listed by
// `onlybash config`. A key neither knows is still an error, so typos are
// caught. Claude Code's environment variables are applied here too, as
// the last layer over the files (see internal/envvar for the naming rule).

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
)

// claudeCodeOnlyKeys are Claude Code settings OnlyBash accepts but does not
// use: features it does not have (IDE, claude.ai, voice, OTel …)
// or terminal UI details of Claude Code's own.
var claudeCodeOnlyKeys = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`advisorModel agent agentPushNotifEnabled allowAllClaudeAiMcps
	allowClaudeInChromeWithManagedMcp allowedAdminConsoleOrgUUIDs allowedChannelPlugins
	allowedMcpServers allowedProviders allowManagedMcpServersOnly
	allowManagedPermissionRulesOnly alwaysThinkingEnabled askUserQuestionTimeout appendPlugins attribution
	attributionProject attributionProjectPolicy autoConnectIde autoContinueAtUsageLimit autoInstallIdeExtension
	autoScrollEnabled autoUpdatesChannel availableModelsMatch
	awaySummaryEnabled awsAuthRefresh awsCredentialExport bashEditDiffEnabled bashOutputMaxChars
	blockedMarketplaces browserExternalPageTools channelsEnabled claudeInChromeDefaultEnabled claudeMd
	claudeMdExcludes companyAnnouncements copyFullResponse copyOnSelect crossSessionInbound
	customHeadersHelper defaultShell defaultToAgentsView deniedMcpServers desktopMcpServersListScope
	desktopSessionCleanupPeriodDays dialogExpiry diffTool disableAgentView disableArtifact
	disableBrowserExternalNavigation disableClaudeAiConnectors
	disableCommandPluginSources disableDeepLinkRegistration disableDesktopLocalSessions disableDirectMcpSkills
	disableMobileSimulatorTools disableRemoteControl disableRemotePreviewScripts disableSideloadFlags
	disableWindowsBashCommandSplit disableWorkflows
	emojiCompletionEnabled enableArtifact enableWorkflows enforceAnthropicSignIn
	enforceAvailableModels externalEditorContext fastMode
	fastModePerSessionOptIn feedbackDrafts feedbackSurveyRate fileSuggestion
	footerLinksRegexes forceLoginGatewayUrl forceLoginMethod forceLoginOrgUUID forceRemoteSettingsRefresh
	gatewayInternalNetworks gcpAuthRefresh idleCompaction includeCoAuthoredBy
	includeGitInstructions inputNeededNotifEnabled isolatePeerMachines keybindingFlavor language
	leftArrowOpensAgents managedMcpServers managedSourcesBehavior maxEffortLevel maxProseWidth minimumVersion
	modelOverrides modelPicker otelHeadersHelper parentSettingsBehavior
	permissionExplainerEnabled plansDirectory pluginConfigs pluginSuggestionMarketplaces pluginTrustMessage
	policyHelper precomputeCompactionEnabled prependPlugins
	processWrapper promptSuggestionEnabled prStatusFooterEnabled prUrlTemplate remote remoteControlAtStartup
	requiredMaximumVersion respectGitignore respondToBashCommands
	showClearContextOnPlanAccept showThinkingSummaries showTurnDuration skillListingBudgetFraction
	skillListingMaxDescChars skipAutoPermissionPrompt skipDangerousModePermissionPrompt skipWebFetchPreflight
	spellcheck spinnerTipsEnabled spinnerTipsOverride spinnerVerbs sshConfigs sshHostAllowlist sshHostCommands
	strictKnownMarketplaces strictPluginOnlyCustomization subagentPromptCacheTtl switchModelsOnFlag
	syncClaudeAiPlugins syncClaudeAiSkills syntaxHighlightingDisabled taskOutputMaxChars teammateDefaultModel
	teammateMode terminalProgressBarEnabled terminalTitleFromRename timeFormat timeZone tui ultracode
	useAutoModeDuringPlan verbose viewMode voice voiceEnabled wheelScrollAccelerationEnabled
	workflowKeywordTriggerEnabled workflowSizeGuideline worktree wslInheritsWindowsSettings`) {
		claudeCodeOnlyKeys[k] = true
	}
}

// claudeCodeAliases are Claude Code key names for OnlyBash keys with the
// same meaning.
var claudeCodeAliases = map[string]string{
	"autoCompactEnabled": "autoCompact",
	"autoCompactWindow":  "autoCompactTokens",
	"promptCacheTtl":     "promptCacheTTL",

	"fileCheckpointingEnabled": "fileSnapshots",
}

// decodeSettings reads one settings file: Claude Code aliases become their
// OnlyBash keys, Claude Code keys OnlyBash does not use are set aside in
// s.Ignored, and anything else unknown is an error.
func decodeSettings(data []byte, s *Settings) error {
	if err := decodeKnown(data, s); err != nil {
		return err
	}
	return unknownKeysError(s.unknown)
}

// decodeKnown is decodeSettings, except that unknown keys are listed in
// s.unknown and the rest of the file is read.
func decodeKnown(data []byte, s *Settings) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return errs.Errorf("%w (line %d)", err, 1+bytes.Count(data[:min(int(syntax.Offset), len(data))], []byte("\n")))
		}
		return err
	}
	unknown := takeMisspelledHooks(raw)
	noAuto := string(raw["disableAutoMode"]) == `"disable"` // the key of permissions, at the top
	delete(raw, "disableAutoMode")
	hooks, err := takeHookSettings(raw)
	if err != nil {
		return err
	}
	var ignored, limits []string
	theirs := false // the sandbox object is Claude Code's
	if v, ok := raw["sandbox"]; ok && !hasSandboxMode(v) {
		if own := ownSandbox(v); own != nil {
			raw["sandbox"], theirs = own, true
		}
	}
	for k, v := range raw {
		if to, ok := claudeCodeAliases[k]; ok {
			if _, both := raw[to]; !both {
				raw[to] = v
			}
			delete(raw, k)
			continue
		}
		if claudeCodeOnlyKeys[k] || (k == "sandbox" && !hasSandboxMode(v)) {
			ignored = append(ignored, k)
			if limitAdvice[k] != "" && restricts(k, v) {
				limits = append(limits, k)
			}
			delete(raw, k)
		}
	}
	clean, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(clean, s); err != nil {
		var wrong *json.UnmarshalTypeError
		if errors.As(err, &wrong) && wrong.Field != "" {
			return errs.Errorf("%s: want %s, not %s", wrong.Field, kindName(wrong.Type), wrong.Value)
		}
		return err
	}
	s.unknown = append(unknown, unknownKeys(clean, reflect.TypeFor[Settings](), "")...)
	if theirs && s.Sandbox != nil {
		limits = append(limits, s.Sandbox.fit()...)
		s.unknown = slices.DeleteFunc(s.unknown, func(k unknownKey) bool {
			not := strings.HasPrefix(k.path, "sandbox.")
			if not {
				limits = append(limits, k.path)
			}
			return not
		})
	}
	if p := s.Permissions; p != nil {
		if p.BlockReads {
			limits = append(limits, blockReads)
		}
		if p.BlockWrites {
			limits = append(limits, blockWrites)
		}
	}
	if noAuto {
		if s.Permissions == nil {
			s.Permissions = &PermissionSettings{}
		}
		s.Permissions.DisableAutoMode = "disable"
	}
	if s.AutoMode != nil {
		if s.Permissions == nil {
			s.Permissions = &PermissionSettings{}
		}
		s.Permissions.AutoMode = *s.AutoMode // taskPermissions reads it there
	}
	s.Hooks, s.DisableAllHooks = hooks.Hooks, hooks.DisableAllHooks
	s.AllowManagedHooksOnly, s.EnableHooks = hooks.AllowManagedHooksOnly, hooks.EnableHooks
	s.AllowedHTTPHookURLs, s.HTTPHookAllowedEnvVars = hooks.AllowedHTTPHookURLs, hooks.HTTPHookAllowedEnvVars
	for name, m := range s.ModelSettings {
		if m.MaxEffortLevel != "" {
			key := "modelSettings." + name + ".maxEffortLevel"
			ignored = append(ignored, key)
			if m.MaxEffortLevel != "max" {
				limits = append(limits, key)
			}
		}
		if m.AutoCompactWindow != nil {
			ignored = append(ignored, "modelSettings."+name+".autoCompactWindow")
		}
	}
	sort.Strings(ignored)
	s.Ignored, s.limits = ignored, limits
	return nil
}

// applyEnvLayer applies Claude Code's environment variables that are
// settings in disguise, after every file: the environment wins.
func (s *Settings) applyEnvLayer() {
	if s.Providers == nil {
		s.Providers = map[string]ProviderSettings{}
	}
	// The Anthropic API: ANTHROPIC_BASE_URL, ANTHROPIC_AUTH_TOKEN,
	// ANTHROPIC_CUSTOM_HEADERS, ANTHROPIC_BETAS, ANTHROPIC_MODEL.
	a := s.Providers["anthropic"]
	if v := envvar.Get("ANTHROPIC_BASE_URL"); v != "" {
		a.BaseURL = v
	}
	if v := envvar.Get("ANTHROPIC_AUTH_TOKEN"); v != "" {
		// Sent as "Authorization: Bearer <token>", in place of x-api-key.
		a.APIKey, a.AuthHeader = "Bearer "+v, "Authorization"
	}
	setHeader := func(name, value string) {
		if a.Headers == nil {
			a.Headers = map[string]string{}
		}
		a.Headers[name] = value
	}
	for _, line := range strings.Split(envvar.Get("ANTHROPIC_CUSTOM_HEADERS"), "\n") {
		if name, value, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(name) != "" {
			setHeader(strings.TrimSpace(name), strings.TrimSpace(value))
		}
	}
	if v := envvar.Get("ANTHROPIC_BETAS"); v != "" {
		setHeader("anthropic-beta", v)
	}
	if _, v := envvar.First("ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_MODEL"); v != "" {
		a.Model = v
		if key, _, ok := s.LookupProvider(firstNonEmpty(s.Provider, "anthropic")); ok && key == "anthropic" {
			s.Model = v
		}
	}
	if a.API != "" {
		s.Providers["anthropic"] = a
	}
	// A gateway's /models fills the model list (Claude Code's
	// CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY).
	if envvar.Truthy("ONLYBASH_ENABLE_GATEWAY_MODEL_DISCOVERY") {
		if key, p, ok := s.LookupProvider(firstNonEmpty(s.Provider, "anthropic")); ok {
			on := true
			p.DiscoverModels = &on
			s.Providers[key] = p
		}
	}
}

// IgnoredKeys lists, per settings file, the Claude Code keys OnlyBash
// accepted but does not use.
func IgnoredKeys() map[string][]string {
	out := map[string][]string{}
	for _, p := range SettingsPaths() {
		if st, err := readKnown(p); err == nil && len(st.Ignored) > 0 {
			out[p] = st.Ignored
		}
	}
	return out
}

// kindName is what a settings file must hold for a Go type.
func kindName(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "a text in quotes"
	case reflect.Bool:
		return "true or false"
	case reflect.Slice, reflect.Array:
		return "a list in [ ]"
	case reflect.Struct, reflect.Map:
		return "an object in { }"
	}
	return "a number"
}
