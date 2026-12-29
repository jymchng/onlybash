package config

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// settingSamples are values of the settings whose type does not say what is
// valid.
var settingSamples = map[string][]string{
	"provider": {`"openai"`}, "mode": {`"guided"`, `"autonomous"`}, "webSearch": {`"provider"`}, "notifySpawner": {`"off"`, `"turn"`}, "transport": {`"nats"`}, "logLevel": {`"debug"`}, "logFormat": {`"text"`}, "autoUpdatesChannel": {`"stable"`}, "minimumVersion": {`"0.0.1"`},
	"daemonAutoUpgrade": {`"off"`}, "compactMethod": {`"trim"`}, "effortLevel": {`"high"`}, "maxEffortLevel": {`"low"`}, "theme": {`"light"`},
	"preferredNotifChannel": {`"kitty"`}, "workflowSizeGuideline": {`"small"`}, "timeFormat": {`"12-hour"`}, "timeZone": {`"UTC"`}, "viewMode": {`"focus"`},
	"askUserQuestionTimeout": {`"60s"`}, "editorMode": {`"vim"`}, "defaultShell": {`"powershell"`}, "promptCacheTTL": {`"1h"`}, "executor": {`"docker"`}, "maxProseWidth": {`90`},
	"repeatCallNotice": {`[3]`}, "requiredMinimumVersion": {`"0.0.1"`}, "backgroundWakeLimit": {`1`, `1000`}, "defaultSessionBudgetUsd": {`1`, `1000`},
	"skillOverrides": {`{"x":"off"}`, `{"x":"on"}`}, "sandbox": {`{"mode":"off"}`, `{"enabled":true}`}, "remoteHosts": {`{"x":{"url":"https://x.example"}}`},
	"footerLinksRegexes": {`[{"pattern":"x","url":"https://x.example"}]`}, "statusLine": {`{"type":"command","command":"x"}`}, "fileSuggestion": {`{"type":"command","command":"x"}`},
	"allowedChannelPlugins": {`[{"marketplace":"x","plugin":"y"}]`}, "allowedMcpServers": {`[{"serverName":"x"}]`}, "deniedMcpServers": {`[{"serverName":"x"}]`}, "enabledPlugins": {`{"a@b":true}`},
	"extraKnownMarketplaces": {`{"b":{"source":{"source":"github","repo":"o/r"}}}`}, "strictKnownMarketplaces": {`[{"source":"github","repo":"o/r"}]`}, "blockedMarketplaces": {`[{"source":"github","repo":"o/r"}]`},
	"hooks": {`{"Stop":[{"hooks":[{"type":"command","command":"x"}]}]}`}, "allowedHttpHookUrls": {`["x"]`}, "httpHookAllowedEnvVars": {`["x"]`}, "disableAllHooks": {`true`}, "allowManagedHooksOnly": {`true`}, "enableHooks": {`true`},
	"vimInsertModeRemaps": {`{"jj":"<Esc>"}`}, "modelSettings": {`{"m":{"effortLevel":"high"}}`}, "autoMode": {`{"allow":["x"]}`}, "worktree": {`{"baseRef":"head"}`, `{"symlinkDirectories":["x"]}`},
	"goalFlow": {`{"skipClarify":true}`}, "attribution": {`{"commit":"x"}`}, "spinnerVerbs": {`{"verbs":["x"]}`}, "spinnerTipsOverride": {`{"tips":["x"]}`}, "modelPricing": {`{"m":{"input":1}}`},
	"spellcheck": {`{"enabled":true}`}, "pluginConfigs": {`{"a@b":{"options":{"x":"y"}}}`}, "fabric": {`{"acceptSpawn":true}`},
}

// Each setting is put into a file that came with a repository, and into a local
// one that nobody has said is theirs. What then counts must be in the list below:
// a new setting is not in it until somebody has thought about what a stranger
// could do with it.
func TestEverySettingOfARepository(t *testing.T) {
	counts := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(settingsThatCount), "\n") {
		counts[strings.TrimSpace(line)] = true
	}
	r := newRepo(t)
	effective := func() map[string]any {
		st, err := LoadSettings()
		if err != nil {
			return nil
		}
		b, _ := json.Marshal(st)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		return m
	}
	before := effective()
	kind := reflect.TypeFor[Settings]()
	for i := range kind.NumField() {
		key, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
		switch key {
		case "", "-", "$comment", "$schema":
			continue
		case "env", "permissions", "providers", "mcpServers": // by their parts: TestCommittedKeysAllowList, TestCommittedEnvAllowList
			continue
		}
		samples := settingSamples[key]
		if samples == nil {
			of := kind.Field(i).Type
			if of.Kind() == reflect.Pointer {
				of = of.Elem()
			}
			switch of.Kind() {
			case reflect.Bool:
				samples = []string{"true", "false"}
			case reflect.String:
				samples = []string{`"x"`}
			case reflect.Int, reflect.Float64:
				samples = []string{"7"}
			case reflect.Slice:
				samples = []string{`["x"]`}
			case reflect.Map:
				samples = []string{`{"x":"y"}`}
			}
		}
		if samples == nil {
			t.Errorf("%s: write a value for it into settingSamples", key)
		}
		for _, v := range samples {
			for _, file := range []string{"settings.json", "settings.local.json"} {
				other := map[string]string{"settings.json": "settings.local.json", "settings.local.json": "settings.json"}[file]
				r.write(".onlybash/"+other, "{}")
				r.write(".onlybash/"+file, fmt.Sprintf(`{%q:%s}`, key, v))
				after := effective()
				if after == nil {
					t.Errorf("%s: %s is not valid: write another value into settingSamples", key, v)
					break
				}
				line := key + " " + v
				if inEffect := !reflect.DeepEqual(before[key], after[key]); inEffect != counts[line] {
					t.Errorf("%s in %s, not trusted: counts %t, the list says %t", line, file, inEffect, counts[line])
				}
			}
		}
	}
}

// settingsThatCount are looks, names of what the person has, and switches in the
// direction that allows less. Servers and plugins of the list wait for an approval.
const settingsThatCount = `
provider "openai"
model "x"
mode "guided"
mode "autonomous"
sandboxNetwork false
webTools false
localModelDetection false
projectWorkspace false
subagentWorktrees true
subagentWorktrees false
worktree {"baseRef":"head"}
spawnSessions false
disableSkillShellExecution true
disableWorkflows true
enableWorkflows false
alwaysThinkingEnabled false
useAutoModeDuringPlan false
bashEditDiffEnabled false
notifySpawner "off"
backgroundWake false
backgroundWakeLimit 1
defaultSessionBudgetUsd 1
defaultSessionBudgetUsd 1000
acceptRemoteSpawn false
logLevel "debug"
logFormat "text"
goalFlow {"skipClarify":true}
fileSnapshots true
fileSnapshots false
autoCompact true
autoCompact false
autoCompactTokens 7
compactMethod "trim"
compactKeepTokens 7
effortLevel "high"
maxEffortLevel "low"
modelSettings {"m":{"effortLevel":"high"}}
theme "light"
preferredNotifChannel "kitty"
prefersReducedMotion true
prefersReducedMotion false
spinnerVerbs {"verbs":["x"]}
ultracode false
workflowKeywordTriggerEnabled false
workflowSizeGuideline "small"
spinnerTipsOverride {"tips":["x"]}
idleCompaction false
spinnerTipsEnabled true
spinnerTipsEnabled false
showTurnDuration true
showTurnDuration false
timeFormat "12-hour"
timeZone "UTC"
terminalProgressBarEnabled true
terminalProgressBarEnabled false
showNotificationPreviews false
terminalTitleFromRename true
terminalTitleFromRename false
emojiCompletionEnabled true
emojiCompletionEnabled false
respondToBashCommands false
showThinkingSummaries true
showThinkingSummaries false
promptSuggestionEnabled false
awaySummaryEnabled false
autoContinueAtUsageLimit false
syntaxHighlightingDisabled true
syntaxHighlightingDisabled false
viewMode "focus"
verbose true
verbose false
autoScrollEnabled true
autoScrollEnabled false
wheelScrollAccelerationEnabled true
wheelScrollAccelerationEnabled false
maxProseWidth 90
editorMode "vim"
showClearContextOnPlanAccept true
showClearContextOnPlanAccept false
copyFullResponse true
copyFullResponse false
copyOnSelect true
copyOnSelect false
respectGitignore true
respectGitignore false
bashOutputMaxChars 7
autoMemoryEnabled false
instructionIndex true
instructionIndex false
maxOutputTokens 7
promptCaching true
promptCaching false
promptCacheTTL "1h"
enableAllProjectMcpServers false
disabledMcpjsonServers ["x"]
disabledMcpServers ["x"]
allowedMcpServers [{"serverName":"x"}]
deniedMcpServers [{"serverName":"x"}]
skillOverrides {"x":"off"}
enabledPlugins {"a@b":true}
extraKnownMarketplaces {"b":{"source":{"source":"github","repo":"o/r"}}}
repeatCallNotice [3]
availableModels ["x"]
disableBundledSkills true
fallbackModel ["x"]
`
