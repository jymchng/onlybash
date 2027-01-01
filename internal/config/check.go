package config

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
)

// Check reports settings values that decode but cannot work: an unknown
// provider api or auth, permission mode, autonomy mode, executor and so on.
// Unknown keys are caught by decoding; Check catches the values, so
// `onlybash config set` refuses a typo before it is written and
// `onlybash config check` finds one in a hand-edited file.
func (s *Settings) Check() []error {
	var found []error
	bad := func(key, val, want string) {
		found = append(found, errs.Errorf("%s: %q is not valid (want %s)", key, val, want))
	}
	oneOf := func(key, val string, fold bool, want ...string) {
		if val == "" {
			return
		}
		for _, w := range want {
			if val == w || (fold && strings.EqualFold(val, w)) {
				return
			}
		}
		bad(key, val, strings.Join(want, ", "))
	}
	if s.Mode != "" {
		if _, err := core.ParseAutonomyMode(s.Mode); err != nil {
			bad("mode", s.Mode, "guided, adaptive or autonomous")
		}
	}
	if s.Permissions != nil && s.Permissions.DefaultMode != "" {
		if _, ok := core.ParsePermissionMode(s.Permissions.DefaultMode); !ok {
			bad("permissions.defaultMode", s.Permissions.DefaultMode, "auto, default, acceptEdits, plan, dontAsk or bypassPermissions")
		}
	}
	for _, k := range s.limits {
		if strings.HasSuffix(k, "disableAutoMode") || strings.HasSuffix(k, "disableBypassPermissionsMode") {
			found = append(found, errs.Errorf("%s: its only value is the text %q", k, lockWord))
		}
	}
	if p := s.Permissions; p != nil {
		for key, rules := range map[string][]string{"allow": p.Allow, "ask": p.Ask, "deny": p.Deny} {
			for _, rule := range rules {
				if badRule(rule) {
					bad("permissions."+key, rule, "Tool or Tool(content), with nothing after the closing \")\"")
				}
			}
		}
	}
	oneOf("executor", s.Executor, false, "local", "docker", "none")
	oneOf("transport", s.Transport, false, "memory", "nats")
	oneOf("logLevel", s.LogLevel, false, "debug", "info", "warn", "error")
	oneOf("logFormat", s.LogFormat, false, "json", "text")
	oneOf("promptCacheTTL", s.PromptCacheTTL, false, "5m", "1h", "24h")
	oneOf("workflowSizeGuideline", s.WorkflowSizeGuideline, false, "unrestricted", "small", "medium", "large")
	oneOf("webSearch", s.WebSearch, false, "provider", "default")
	oneOf("compactMethod", s.CompactMethod, false, "text", "warm")
	oneOf("preferredNotifChannel", s.PreferredNotifChannel, false, NotifChannels...)
	oneOf("interfaceLanguage", s.InterfaceLanguage, false, InterfaceLanguages()...)
	effort := func(key, val string) {
		switch _, meant := model.ReadEffort(val); {
		case val == "" || savesEffort(val):
		case meant != "" || model.KnownEffort(strings.ToLower(val)) && val != "max":
			bad(key, val, "probably "+firstNonEmpty(meant, strings.ToLower(val))+": it is "+strings.Join(savedEfforts, ", ")+" or a level of your provider's own, one word")
		default:
			bad(key, val, strings.Join(savedEfforts, ", ")+" or a level of your provider's own, one word")
		}
	}
	effort("effortLevel", s.EffortLevel)
	for _, name := range slices.Sorted(maps.Keys(s.ModelSettings)) {
		effort("modelSettings."+name+".effortLevel", s.ModelSettings[name].EffortLevel)
		if m := s.ModelSettings[name]; m.AutoCompactWindow != nil && m.window() == 0 {
			bad("modelSettings."+name+".autoCompactWindow", fmt.Sprint(m.AutoCompactWindow), `a number of tokens, such as 200000, or "auto"`)
		}
	}
	if s.Worktree != nil {
		oneOf("worktree.baseRef", s.Worktree.BaseRef, false, WorktreeFresh, WorktreeHead)
		oneOf("worktree.bgIsolation", s.Worktree.BgIsolation, false, IsolateWorktree, IsolateNone)
	}
	if s.CompactKeepTokens != nil && *s.CompactKeepTokens < 0 {
		bad("compactKeepTokens", fmt.Sprint(*s.CompactKeepTokens), "0 (keep none) or a number of tokens")
	}
	for _, m := range s.FallbackModel {
		if strings.TrimSpace(m) == "" {
			bad("fallbackModel", m, `names of models, such as ["model-a", "model-b"]`)
		}
	}
	if s.Sandbox != nil {
		found = append(found, s.Sandbox.check()...)
	}
	if s.AgentRetentionDays != nil && *s.AgentRetentionDays < -1 {
		bad("agentRetentionDays", fmt.Sprint(*s.AgentRetentionDays), "-1 (never), 0 (immediately) or a positive number of days")
	}
	if d := s.CleanupPeriodDays; d != nil && *d < 1 {
		bad("cleanupPeriodDays", fmt.Sprint(*d), "1 or more days; leave it out to keep every conversation")
	}
	for _, n := range s.RepeatCallNotice {
		if n < 2 {
			bad("repeatCallNotice", fmt.Sprint(n), "counts of 2 or more, such as [3, 5, 8]")
		}
	}
	found = append(found, s.checkScreen()...)
	found = append(found, checkPrices("modelPricing", s.ModelPricing)...)
	if s.GoalFlow != nil {
		_, gf := s.ResolveGoalFlow()
		found = append(found, gf...)
	}
	names := make([]string, 0, len(s.Providers))
	for n := range s.Providers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		p := s.Providers[n]
		key := "providers." + n
		oneOf(key+".api", p.API, false, "openai", "responses", "anthropic", "codex", "fake")
		oneOf(key+".auth", p.Auth, true, "apiKey", "optional", "none", "chatgpt-oauth", AuthAWS, AuthGoogle, AuthAzure)
		if p.PromptCache != "" {
			if _, err := model.ParseCacheStyle(p.PromptCache); err != nil {
				bad(key+".promptCache", p.PromptCache, "auto, cache_control, key or off")
			}
		}
		if p.InCloud() && !p.signsIn(AuthAzure) && p.API != "" && p.API != string(model.WireAnthropic) {
			bad(key+".api", p.API, "anthropic, with auth "+p.Auth)
		}
		if r := p.Reasoning; r != nil {
			api := p.API
			if api == "" {
				// The file only overrides a built-in provider.
				_, def, _ := BuiltinSettings().LookupProvider(n)
				api = def.API
			}
			if style, err := model.ParseReplayStyle(r.Replay); err != nil {
				bad(key+".reasoning.replay", r.Replay, "none, reasoning_content, reasoning, reasoning_details, parts or thinking")
			} else if w := style.Wire(); w != "" && api != "" && api != string(w) {
				found = append(found, errs.Errorf("%s.reasoning.replay: %q needs api %q, not %q", key, r.Replay, w, api))
			}
			for _, e := range r.Efforts {
				if level, _ := model.ReadEffort(e); level == "" || level != e {
					bad(key+".reasoning.efforts", e, "low, medium, high, xhigh, max or a level of the provider's own, one word")
				}
			}
		}
		found = append(found, checkPrices(key+".modelPricing", p.ModelPricing)...)
		if b := p.BaseURL; b != "" && !strings.HasPrefix(b, "http://") && !strings.HasPrefix(b, "https://") {
			bad(key+".baseUrl", b, "an http:// or https:// URL")
		}
	}
	return found
}

// badRule reports a permission rule that is neither Tool nor Tool(content),
// and so is about no call at all.
func badRule(rule string) bool {
	rule = strings.TrimSpace(rule)
	open := strings.IndexByte(rule, '(')
	return rule == "" || open == 0 || open > 0 != strings.HasSuffix(rule, ")")
}
