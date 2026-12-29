package config

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
)

// flagSamples has a value for every key of Settings that is not its default.
// A new key fails TestEveryKeyOfTheSettingsFlag until it has one here and a
// line in flagUses.
var flagSamples = map[string]string{
	"provider": `"openai"`, "model": `"big-1"`, "mode": `"guided"`, "effortLevel": `"high"`, "modelSettings": `{"big-1":{"effortLevel":"low","maxEffortLevel":"low"}}`,
	"theme": `"light"`, "statusLine": `{"type":"command","command":"echo x"}`, "preferredNotifChannel": `"terminal_bell"`,
	"askUserQuestionTimeout": `"5m"`, "editorMode": `"vim"`, "vimInsertModeRemaps": `{"jj":"<Esc>"}`, "mcpServers": `{"s":{"command":"srv"}}`,
	"interfaceLanguage": `"de"`, "axScreenReader": `true`, "prefersReducedMotion": `true`, "localModelDetection": `false`,
	"spinnerVerbs": `{"mode":"replace","verbs":["Thinking"]}`, "spinnerTipsEnabled": `false`, "spinnerTipsOverride": `{"label":"Acme","tips":["Read the wiki",{"id":"a","text":"b"}]}`, "footerLinksRegexes": `[{"type":"regex","pattern":"A-1","url":"https://x.example/"}]`, "externalEditorContext": `true`, "spellcheck": `{"enabled":true}`, "idleCompaction": `false`, "showTurnDuration": `false`, "timeFormat": `"24-hour"`,
	"timeZone": `"UTC"`, "terminalProgressBarEnabled": `false`, "terminalTitleFromRename": `false`, "showNotificationPreviews": `false`, "emojiCompletionEnabled": `false`, "syntaxHighlightingDisabled": `true`, "promptSuggestionEnabled": `true`, "awaySummaryEnabled": `false`, "autoContinueAtUsageLimit": `false`,

	"permissions": `{"ask":["Bash(ls)"]}`, "sandbox": `{"mode":"read-only"}`, "sandboxNetwork": `false`,
	"autoMode": `{"allow":["$defaults","Deploys to staging."]}`,
	"webTools": `false`, "projectWorkspace": `false`, "subagentWorktrees": `false`, "worktree": `{"baseRef":"head"}`, "spawnSessions": `false`,
	"disableSkillShellExecution": `true`, "disableWorkflows": `true`, "enableWorkflows": `false`, "alwaysThinkingEnabled": `false`, "showThinkingSummaries": `true`, "workflowSizeGuideline": `"small"`, "ultracode": `true`, "workflowKeywordTriggerEnabled": `false`, "agentDefinitions": `false`, "agentModels": `{"haiku":"small-1"}`,
	"notifySpawner": `"queue"`, "backgroundWake": `false`, "backgroundWakeLimit": `3`, "fileSnapshots": `false`,
	"autoCompact": `false`, "autoCompactTokens": `50000`, "compactMethod": `"warm"`, "webSearch": `"provider"`, "compactKeepTokens": `9000`,
	"autoMemoryEnabled": `false`, "autoMemoryDirectory": `"/tmp/mem"`, "instructionIndex": `false`,
	"maxOutputTokens": `1234`, "promptCaching": `false`, "promptCacheTTL": `"1h"`, "repeatCallNotice": `[7,9]`,
	"enableAllProjectMcpServers": `true`, "enabledMcpjsonServers": `["pj"]`, "disabledMcpjsonServers": `["pj"]`, "disabledMcpServers": `["mine"]`,
	"allowedMcpServers": `[]`, "deniedMcpServers": `[{"serverName":"mine"}]`, "maxEffortLevel": `"low"`,
	"allowManagedMcpServersOnly": `true`, "allowManagedPermissionRulesOnly": `true`, "strictKnownMarketplaces": `[]`, "blockedMarketplaces": `[{"source":"skills-dir"}]`,
	"skillOverrides": `{"deploy":"off"}`, "availableModels": `["small-*"]`, "fallbackModel": `["small-1"]`, "disableAllHooks": `true`,
	"defaultSessionBudgetUsd": `2.5`, "outputStyle": `"Concise"`, "agent": `"reviewer"`,
	"language": `"Welsh"`, "attribution": `{"commit":"Made-With: x"}`, "includeCoAuthoredBy": `false`, "claudeMdExcludes": `["**/CLAUDE.md"]`, "claudeMd": `"rule"`,
	"companyAnnouncements": `["hello"]`, "respectGitignore": `false`, "copyFullResponse": `true`, "copyOnSelect": `false`, "respondToBashCommands": `false`, "defaultShell": `"powershell"`, "showClearContextOnPlanAccept": `true`, "viewMode": `"focus"`, "verbose": `true`, "autoScrollEnabled": `false`, "wheelScrollAccelerationEnabled": `false`, "maxProseWidth": `80`, "fileSuggestion": `{"type":"command","command":"ls"}`, "bashOutputMaxChars": `9000`, "useAutoModeDuringPlan": `false`, "bashEditDiffEnabled": `true`,

	"server": `"http://127.0.0.1:1"`, "apiToken": `"x"`, "env": `{"A_B":"c"}`, "providers": `{"p":{"api":"openai","baseUrl":"http://127.0.0.1:1"}}`,
	"apiAddr": `"127.0.0.1:1"`, "dataDir": `"/tmp/d"`, "executor": `"docker"`, "sandboxImage": `"img"`,
	"remoteHosts": `{"h":{"url":"http://127.0.0.1:1"}}`, "acceptRemoteSpawn": `false`, "fabric": `{"acceptSpawn":true}`, "transport": `"nats"`,
	"natsUrl": `"nats://127.0.0.1:1"`, "dbUrl": `"x"`, "logLevel": `"debug"`, "logFormat": `"json"`, "daemonIdleMinutes": `7`,
	"daemonAutoUpgrade": `"off"`, "agentRetentionDays": `3`, "cleanupPeriodDays": `3`, "goalFlow": `{}`,
	"modelPricing": `{"big-1":{}}`, "apiKeyHelper": `"echo x"`, "customHeadersHelper": `"echo x"`, "awsAuthRefresh": `"echo x"`, "awsCredentialExport": `"echo x"`, "gcpAuthRefresh": `"echo x"`, "enabledPlugins": `{"a@b":true}`, "pluginConfigs": `{"a@b":{"options":{"x":"y"}}}`,
	"extraKnownMarketplaces": `{"b":{"source":{"source":"directory","path":"/tmp/x"}}}`,
	"hooks":                  `{"Stop":[{"hooks":[{"type":"command","command":"true"}]}]}`, "allowManagedHooksOnly": `true`, "enableHooks": `false`,
	"allowedHttpHookUrls": `["https://a.example/*"]`, "httpHookAllowedEnvVars": `["A_TOKEN"]`,

	"budgetExceededCommand": `"true"`, "disableWebUI": `true`, "webUINewConversations": `true`, "strictPluginOnlyCustomization": `["mcp"]`, "channelsEnabled": `false`, "allowedChannelPlugins": `[]`,

	"deniedModels": `["big-1"]`, "requiredMinimumVersion": `"99.0.0"`, "autoUpdatesChannel": `"stable"`, "minimumVersion": `"1.2.3"`, "disableBundledSkills": `true`,

	"$comment": `"why"`, "$schema": `"https://example.com"`,
}

// flagBase is what the user's file says before, where a key only changes
// something else than the default.
var flagBase = map[string]string{
	"sandboxNetwork": `{"sandboxNetwork":true}`, "disabledMcpjsonServers": `{"enableAllProjectMcpServers":true}`, "disabledMcpServers": `{"mcpServers":{"mine":{"command":"m"}}}`,
	"allowedMcpServers": `{"mcpServers":{"mine":{"command":"m"}}}`, "deniedMcpServers": `{"mcpServers":{"mine":{"command":"m"}}}`,
}

// readFor is what a run gets from the settings for a key, by the functions
// the daemon calls. Every flagTask key is in it.
var readFor = map[string]func(dir string, f *Settings) any{
	"permissions":                func(dir string, f *Settings) any { p, _ := ReadTaskPermissions(dir, nil, f); return p.Ask },
	"autoMode":                   func(dir string, f *Settings) any { p, _ := ReadTaskPermissions(dir, nil, f); return p.AutoMode },
	"sandbox":                    func(_ string, f *Settings) any { s, _ := SandboxSetting(f); return s.ModeName() },
	"sandboxNetwork":             func(_ string, f *Settings) any { return loaded(f).SandboxNetworkOn() },
	"webTools":                   flagSwitch(func(w Switches) bool { return w.WebTools }),
	"projectWorkspace":           flagSwitch(func(w Switches) bool { return w.ProjectWorkspace }),
	"subagentWorktrees":          flagSwitch(func(w Switches) bool { return w.SubagentWorktrees }),
	"worktree":                   func(dir string, f *Settings) any { return Worktrees(dir, f).BaseRef },
	"spawnSessions":              flagSwitch(func(w Switches) bool { return w.SpawnSessions }),
	"disableSkillShellExecution": flagSwitch(func(w Switches) bool { return w.SkillCommands }),
	"disableWorkflows":           flagSwitch(func(w Switches) bool { return w.Workflows }),
	"enableWorkflows":            flagSwitch(func(w Switches) bool { return w.Workflows }),
	"alwaysThinkingEnabled":      func(dir string, f *Settings) any { return ThinkingOff(dir, nil, f) },
	"showThinkingSummaries":      func(dir string, f *Settings) any { return ThinkingSummaries(dir, nil, f) },
	"workflowSizeGuideline":      func(dir string, f *Settings) any { return WorkflowSize(dir, f) },
	"agentDefinitions":           func(_ string, f *Settings) any { return loaded(f).AgentDefinitions },
	"agentModels":                func(_ string, f *Settings) any { return loaded(f).AgentModels },
	"availableModels":            func(_ string, f *Settings) any { return loaded(f).AvailableModels },
	"fallbackModel":              func(_ string, f *Settings) any { return loaded(f).FallbackModel },
	"notifySpawner":              func(_ string, f *Settings) any { return NotifySpawnerMode(f) },
	"backgroundWake":             func(dir string, f *Settings) any { on, _ := BackgroundWake(dir, f); return on },
	"backgroundWakeLimit":        func(dir string, f *Settings) any { _, n := BackgroundWake(dir, f); return n },
	"fileSnapshots":              func(dir string, f *Settings) any { return FileSnapshotsEnabled(dir, f) },
	"autoCompact":                func(_ string, f *Settings) any { return AutoCompactThreshold(f) },
	"autoCompactTokens":          func(_ string, f *Settings) any { return AutoCompactThreshold(f) },
	"webSearch":                  func(_ string, f *Settings) any { return ProviderSearch(f) },
	"compactMethod":              func(_ string, f *Settings) any { return CompactWarm(f) },
	"compactKeepTokens":          func(_ string, f *Settings) any { return CompactKeepTokens(f) },
	"autoMemoryEnabled":          func(dir string, f *Settings) any { _, m, _ := ProjectMemory(dir, f); return m },
	"autoMemoryDirectory":        func(dir string, f *Settings) any { _, m, _ := ProjectMemory(dir, f); return m },
	"instructionIndex": func(dir string, f *Settings) any {
		ix, _ := InstructionIndex(context.Background(), dir, memory.NewIndexer(), f)
		return ix.Unlisted
	},
	"defaultSessionBudgetUsd":    flagBudget,
	"outputStyle":                func(dir string, f *Settings) any { s, _ := ActiveOutputStyle(dir, nil, f); return s.Name },
	"agent":                      func(dir string, f *Settings) any { n, _ := MainAgent(dir, nil, f); return n },
	"language":                   func(dir string, f *Settings) any { return WritingInstructions(dir, false, f) },
	"attribution":                func(dir string, f *Settings) any { return WritingInstructions(dir, false, f) },
	"includeCoAuthoredBy":        func(dir string, f *Settings) any { return WritingInstructions(dir, false, f) },
	"claudeMdExcludes":           func(dir string, f *Settings) any { l, _, _ := ProjectMemory(dir, f); return len(l) },
	"useAutoModeDuringPlan":      func(dir string, f *Settings) any { return AutoModeDuringPlan(dir, f) },
	"bashEditDiffEnabled":        func(dir string, f *Settings) any { return BashEditDiff(dir, f) },
	"bashOutputMaxChars":         func(dir string, f *Settings) any { return BashOutputLimit(dir, f) },
	"maxOutputTokens":            func(_ string, f *Settings) any { return MaxOutputTokens(f) },
	"promptCaching":              func(_ string, f *Settings) any { off, _ := PromptCachePolicy(f); return off },
	"promptCacheTTL":             func(_ string, f *Settings) any { _, ttl := PromptCachePolicy(f); return ttl },
	"repeatCallNotice":           func(_ string, f *Settings) any { return RepeatCallNotice(f) },
	"enableAllProjectMcpServers": serverState,
	"enabledMcpjsonServers":      serverState,
	"disabledMcpjsonServers":     serverState,
	"disabledMcpServers":         serverState,
	"allowedMcpServers":          serverState,
	"deniedMcpServers":           serverState,
	"maxEffortLevel":             func(dir string, f *Settings) any { return EffortCap(dir, nil, f)("big-1") },
	"modelSettings":              func(dir string, f *Settings) any { return EffortCap(dir, nil, f)("big-1") },
	"skillOverrides":             func(dir string, f *Settings) any { o, _ := SkillOverrides(dir, f); return o["deploy"] },
	"disableBundledSkills":       func(dir string, f *Settings) any { return BundledSkillsOff(dir, f) },
	"disableAllHooks":            nil,               // hooks.Load reads it: TestSettingsFlagInASession
	"env":                        nil, "hooks": nil, // TestSettingsFlagEnv, server.TestSettingsHooksAndEnv
}

func loaded(f *Settings) *Settings {
	st, err := LoadSettings(f)
	if err != nil {
		panic(err)
	}
	return st
}

func flagSwitch(of func(Switches) bool) func(string, *Settings) any {
	return func(dir string, f *Settings) any { w, _ := ReadSwitches(dir, nil, f); return of(w) }
}

func flagBudget(dir string, f *Settings) any {
	w, _ := ReadSwitches(dir, nil, f)
	return w.SessionBudgetUSD
}

func serverState(dir string, f *Settings) any {
	list, _ := MCPEntries(dir, f)
	if i := slices.IndexFunc(list, func(e mcp.Entry) bool { return e.Name == "mine" }); i >= 0 {
		list[i].Blocked, _, _ = strings.Cut(list[i].Blocked, " in ") // the file
		return list[i]
	}
	for _, e := range list {
		if e.Name == "pj" {
			return e
		}
	}
	return "missing"
}

func field(s *Settings, key string) (out any) {
	s.eachKey(func(k string, v reflect.Value) {
		if k == key {
			out = v.Interface()
		}
	})
	return out
}

func parseFlag(t *testing.T, text string) *Settings {
	t.Helper()
	s, err := ParseSettingsArg(text)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return s
}

// Every key that a settings file knows does the same in --settings, or the
// start says that it cannot. None is left out in silence.
func TestEveryKeyOfTheSettingsFlag(t *testing.T) {
	(&Settings{}).eachKey(func(key string, _ reflect.Value) {
		t.Run(key, func(t *testing.T) {
			use, sample := flagUses[key], flagSamples[key]
			if use == 0 || sample == "" {
				t.Fatalf("%s is new: say in flagUses who reads it from --settings, and give it a sample here", key)
			}
			dir, paths := settledFiles(t)
			t.Chdir(dir)
			save(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"pj":{"command":"srv"}}}`)
			text := `{"` + key + `":` + sample + `}`
			inFile := text
			if base := flagBase[key]; base != "" {
				save(t, paths[SourceUser], base)
				inFile = strings.TrimSuffix(base, "}") + "," + text[1:]
			}
			flag := parseFlag(t, text)
			before := field(loaded(nil), key)
			err := FlagProblem(flag)

			if use == flagDaemon {
				if err == nil || !strings.Contains(err.Error(), key) {
					t.Fatalf("not refused by name: %v", err)
				}
				save(t, paths[SourceUser], text)
				if err := FlagProblem(flag); err != nil {
					t.Fatalf("a copy of the settings file is refused: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, err := flag.TaskFlag()
			if err != nil {
				t.Fatal(err)
			}
			if use != flagTask {
				if raw != "" {
					t.Fatalf("sent to the daemon: %s", raw)
				}
				if use == flagNote {
					return
				}
				UseFlag(flag)
				defer UseFlag(nil)
				got := field(loaded(nil), key)
				if reflect.DeepEqual(got, before) {
					t.Fatalf("no effect in the terminal: %v", got)
				}
				UseFlag(nil)
				save(t, paths[SourceUser], text)
				if want := field(loaded(nil), key); !reflect.DeepEqual(got, want) {
					t.Errorf("got %v, the settings file gives %v", got, want)
				}
				return
			}

			sent, err := ParseTaskFlag(raw, false)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(field(sent, key), field(flag, key)) {
				t.Fatalf("arrives as %v, not %v", field(sent, key), field(flag, key))
			}
			if _, err := ParseTaskFlag(raw, true); (err == nil) != (key == "permissions") {
				t.Errorf("on a shared server: %v", err)
			}
			read, ok := readFor[key]
			if !ok {
				t.Fatalf("%s: name the function that a run reads it with", key)
			}
			if read == nil {
				return
			}
			plain, got := read(dir, nil), read(dir, sent)
			if reflect.DeepEqual(got, plain) {
				t.Fatalf("no effect on a run: %v", got)
			}
			save(t, paths[SourceUser], inFile)
			if want := read(dir, nil); !reflect.DeepEqual(got, want) {
				t.Errorf("got %v, the settings file gives %v", got, want)
			}
		})
	})
}

func TestEveryPermissionKeyOfTheSettingsFlag(t *testing.T) {
	samples := map[string]string{
		"allow": `["Bash(a)"]`, "ask": `["Bash(b)"]`, "deny": `["Bash(c)"]`, "additionalDirectories": `["/tmp/x"]`, "defaultMode": `"plan"`,
		"disableBypassPermissionsMode": `"disable"`, "disableAutoMode": `"disable"`, "denyInsteadOfPrompting": `true`,
		"blockReadsOutsideWorkingDirectories": `true`, "blockWritesOutsideWorkingDirectories": `true`,
	}
	typ := reflect.TypeFor[PermissionSettings]()
	for i := range typ.NumField() {
		key, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		if key == "$comment" || key == "-" { // "-" is autoMode, a key of its own
			continue
		}
		if samples[key] == "" {
			t.Errorf("permissions.%s is new: give it a sample here", key)
			continue
		}
		for _, sources := range [][]string{nil, {"none"}, {SourceProject}} {
			dir, paths := settledFiles(t)
			text := `{"permissions":{"` + key + `":` + samples[key] + `}}`
			raw, _ := parseFlag(t, text).TaskFlag()
			sent, err := ParseTaskFlag(raw, false)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ReadTaskPermissions(dir, sources, sent)
			if err != nil {
				t.Fatal(err)
			}
			save(t, paths[SourceUser], text)
			want, _ := ReadTaskPermissions(dir, nil)
			if a, b := reflect.ValueOf(got).Elem().Field(i), reflect.ValueOf(want).Elem().Field(i); a.IsZero() || !reflect.DeepEqual(a.Interface(), b.Interface()) {
				t.Errorf("permissions.%s with sources %v: %v, the settings file gives %v", key, sources, a, b)
			}
		}
	}
}

// Over the project's own files, under the managed ones.
func TestSettingsFlagPlaceInTheOrder(t *testing.T) {
	dir, paths := settledFiles(t)
	t.Chdir(dir)
	flag := parseFlag(t, `{"maxOutputTokens":3,"permissions":{"defaultMode":"plan","deny":["Bash(flag)"]},"webTools":true}`)
	save(t, paths[SourceUser], `{"maxOutputTokens":1,"permissions":{"defaultMode":"auto","deny":["Bash(user)"]}}`)
	save(t, paths[SourceLocal], `{"maxOutputTokens":2,"webTools":false}`)
	check := func(tokens int, mode string, web bool, deny ...string) {
		t.Helper()
		p, err := ReadTaskPermissions(dir, nil, flag)
		if err != nil {
			t.Fatal(err)
		}
		w, _ := ReadSwitches(dir, nil, flag)
		if got := MaxOutputTokens(flag); got != tokens || p.DefaultMode != mode || !slices.Equal(p.Deny, deny) || w.WebTools != web {
			t.Errorf("tokens %d, mode %s, deny %v, web %v", got, p.DefaultMode, p.Deny, w.WebTools)
		}
	}
	check(3, "plan", true, "Bash(user)", "Bash(flag)")
	save(t, paths["managed"], `{"maxOutputTokens":4,"webTools":false,"permissions":{"defaultMode":"manual","deny":["Bash(managed)"]}}`)
	check(4, "manual", false, "Bash(user)", "Bash(flag)", "Bash(managed)")
	if data, _ := json.Marshal(flag); strings.Contains(string(data), "managed") {
		t.Errorf("reading changed the flag's own values: %s", data)
	}
	var from []string
	for _, r := range PermissionRules(dir, nil, flag) {
		from = append(from, r.Scope)
	}
	if want := []string{ScopeUser, ScopeFlag, ScopeManaged}; !slices.Equal(from, want) {
		t.Errorf("rules from %v, want %v", from, want)
	}
}

// --settings makes the person's sandbox stricter, never looser.
func TestSettingsFlagSandbox(t *testing.T) {
	_, paths := settledFiles(t)
	save(t, paths[SourceUser], `{"sandbox":{"mode":"workspace-write","allowUnsandboxed":false}}`)
	for text, ok := range map[string]bool{
		`{"mode":"read-only"}`: true,
		`{"mode":"workspace-write","filesystem":{"denyRead":["~/x"]}}`: true,
		`{"mode":"off"}`: false,
		`{"mode":"workspace-write","allowUnsandboxed":true}`:                   false,
		`{"mode":"workspace-write","filesystem":{"allowWrite":["/srv/data"]}}`: false,
		`{"mode":"workspace-write","filesystem":{"allowRead":["/srv/data"]}}`:  false,
		`{"mode":"workspace-write","credentials":{"preset":"none"}}`:           false,
	} {
		flag := parseFlag(t, `{"sandbox":`+text+`}`)
		if err := FlagProblem(flag); (err == nil) != ok {
			t.Errorf("%s: %v", text, err)
		}
		s, err := SandboxSetting(flag)
		if err != nil || !s.On() || s.UnsandboxedAllowed() || len(s.Filesystem.AllowWrite)+len(s.Filesystem.AllowRead) > 0 || !s.HidesLogins() {
			t.Errorf("%s: %+v %v", text, s, err)
		}
	}
	// An object without "enabled" does not ask for the sandbox to be off, one
	// that says false does.
	for text, ok := range map[string]bool{
		`{"network":{"strictAllowlist":true}}`:                                      true,
		`{"enabled":true,"network":{"strictAllowlist":true}}`:                       true,
		`{"enabled":false,"network":{"strictAllowlist":true}}`:                      false,
		`{"network":{"strictAllowlist":true,"allowedDomains":["new.example.com"]}}`: false,
	} {
		for _, own := range []string{`{"enabled":true}`, `{"mode":"workspace-write"}`, `{"mode":"read-only"}`} {
			if ok && strings.Contains(text, "enabled") && strings.Contains(own, "read-only") {
				continue // workspace-write is asked for
			}
			save(t, paths[SourceUser], `{"sandbox":`+own+`}`)
			flag := parseFlag(t, `{"sandbox":`+text+`}`)
			if err := FlagProblem(flag); (err == nil) != ok {
				t.Errorf("%s over %s: %v", text, own, err)
			}
			raw, err := flag.TaskFlag()
			if err != nil {
				t.Fatal(err)
			}
			sent, err := ParseTaskFlag(raw, false)
			if err != nil {
				t.Fatal(err)
			}
			if s, err := SandboxSetting(sent); err != nil || !s.On() || !s.Network.Closed() {
				t.Errorf("%s over %s: %+v %v", text, own, s, err)
			}
		}
	}
	// Alone it turns nothing on.
	save(t, paths[SourceUser], `{}`)
	raw, err := parseFlag(t, `{"sandbox":{"network":{"strictAllowlist":true}}}`).TaskFlag()
	if err != nil {
		t.Fatal(err)
	}
	if sent, err := ParseTaskFlag(raw, false); err != nil || sent.Sandbox.On() {
		t.Errorf("%s: %+v %v", raw, sent, err)
	}
	if FlagProblem(parseFlag(t, `{"sandboxNetwork":false}`)) != nil {
		t.Error("the network cannot be turned off")
	}
}

// The budget of a conversation beats the project's, not the administrator's,
// and stays its own.
func TestSettingsFlagBudget(t *testing.T) {
	dir, paths := settledFiles(t)
	knownBudget.Store(nil)
	flag := parseFlag(t, `{"defaultSessionBudgetUsd":4}`)
	want := func(f *Settings, usd float64) {
		t.Helper()
		if got := flagBudget(dir, f); got != usd {
			t.Errorf("budget %v, want %v", got, usd)
		}
	}
	save(t, paths[SourceUser], `{"defaultSessionBudgetUsd":3}`)
	save(t, paths[SourceProject], `{"defaultSessionBudgetUsd":1}`)
	want(nil, 1)
	want(flag, 4)
	save(t, paths["managed"], `{"defaultSessionBudgetUsd":2}`)
	want(flag, 2)
	save(t, paths["managed"], `{}`)
	want(nil, 1)
	want(flag, 4)
	save(t, paths[SourceUser], `{broken`)
	want(nil, 3) // what was known, not the other conversation's
	want(flag, 3)
	if err := FlagProblem(parseFlag(t, `{"defaultSessionBudgetUsd":-1}`)); err == nil {
		t.Error("a negative budget is accepted")
	}
}

// Card #408: env is for what the conversation starts. Names that OnlyBash
// reads are refused, and nothing changes in this process.
func TestSettingsFlagEnv(t *testing.T) {
	_, paths := settledFiles(t)
	for _, name := range []string{"ANTHROPIC_BASE_URL", "https_proxy", "HOME", "ONLYBASH_NEW", "CLAUDE_CODE_X", "A=B", ""} {
		body, _ := json.Marshal(map[string]any{"env": map[string]string{name: "s3cret-value"}})
		flag := parseFlag(t, string(body))
		if err := FlagProblem(flag); err == nil || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("%q: %v", name, err)
		}
		if _, err := ParseTaskFlag(string(body), false); err == nil || strings.Contains(err.Error(), "s3cret") {
			t.Errorf("the daemon takes %q: %v", name, err)
		}
	}
	const own = `{"env":{"ANTHROPIC_BASE_URL":"http://127.0.0.1:1","PATH":"/x","LD_PRELOAD":"/y.so","OB_FLAG_X":"1"}}`
	save(t, paths[SourceUser], `{"env":{"ANTHROPIC_BASE_URL":"http://127.0.0.1:1"}}`)
	flag := parseFlag(t, own)
	if err := FlagProblem(flag); err != nil {
		t.Fatal(err)
	}
	raw, err := flag.TaskFlag()
	if err != nil {
		t.Fatal(err)
	}
	sent, err := ParseTaskFlag(raw, false)
	if want := map[string]string{"PATH": "/x", "LD_PRELOAD": "/y.so", "OB_FLAG_X": "1"}; err != nil || !reflect.DeepEqual(sent.Env, want) {
		t.Errorf("sent %v %v", sent, err)
	}
	UseFlag(flag)
	defer UseFlag(nil)
	if s, err := LoadSettings(); err != nil || s.Env["OB_FLAG_X"] != "" || s.Env["ANTHROPIC_BASE_URL"] == "" {
		t.Errorf("this process would take it: %v %v", s.Env, err)
	}
	if got := PersonalKeys(`{"env":{"A_B":"1"},"hooks":{"Stop":[]},"webTools":false}`); !reflect.DeepEqual(got, []string{"env", "hooks"}) {
		t.Errorf("%v", got)
	}
}
