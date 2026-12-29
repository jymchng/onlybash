package config

import (
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/envvar"
)

// DefaultAutoCompactTokens is the window that a conversation is summarised in
// when no setting names another.
const DefaultAutoCompactTokens = 400_000

// AutoCompactThreshold is the window, in tokens, that a conversation is
// compacted in; 0 means auto-compaction is off. CompactAt says when it starts.
//
// It reads the settings files on every call, so `/autocompact` and
// `onlybash config set autoCompact…` reach a running daemon without a
// restart. ONLYBASH_AUTOCOMPACT_TOKENS wins over the files ("0" or "off"
// disables).
func AutoCompactThreshold(flag ...*Settings) int {
	// Claude Code's DISABLE_AUTO_COMPACT and DISABLE_COMPACT turn it off.
	if envvar.Truthy("DISABLE_AUTO_COMPACT") || envvar.Truthy("DISABLE_COMPACT") {
		return 0
	}
	// ONLYBASH_AUTO_COMPACT_WINDOW (CLAUDE_CODE_AUTO_COMPACT_WINDOW) is the
	// window compaction works against; ONLYBASH_AUTOCOMPACT_PCT_OVERRIDE
	// (CLAUDE_AUTOCOMPACT_PCT_OVERRIDE) compacts at that share of it.
	if pct, ok := envvar.Int("ONLYBASH_AUTOCOMPACT_PCT_OVERRIDE"); ok && pct > 0 && pct <= 100 {
		return compactWindow(flag...) * pct / 100
	}
	if w, err := ParseTokens(envvar.Get("ONLYBASH_AUTO_COMPACT_WINDOW")); err == nil && w > 0 {
		return w
	}
	if v := strings.TrimSpace(os.Getenv("ONLYBASH_AUTOCOMPACT_TOKENS")); v != "" {
		if strings.EqualFold(v, "off") || strings.EqualFold(v, "false") {
			return 0
		}
		if n, err := ParseTokens(v); err == nil {
			return n
		}
	}
	st, err := LoadSettings(flag...)
	if err != nil {
		return DefaultAutoCompactTokens
	}
	if st.AutoCompact != nil && !*st.AutoCompact {
		return 0
	}
	if st.AutoCompactTokens > 0 {
		return st.AutoCompactTokens
	}
	return DefaultAutoCompactTokens
}

// compactRoom is what is left of a window when compaction starts, as in Claude
// Code, whose documentation names 367,000 of 400,000 tokens and 967,000 of 1,000,000.
const compactRoom = 33_000

// CompactAt is the context size at which a run compacts. window is what
// AutoCompactThreshold says, 0 for never; model is the model's own context window, 0 when
// that is not known, and the smaller of the two counts. A small window leaves a
// fifth. ONLYBASH_AUTOCOMPACT_TOKENS and the percentage name the size itself,
// which only the model's window lowers.
func CompactAt(window, model int) int {
	room := func(w int) int { return w - min(compactRoom, w/5) }
	if model < 32_000 { // too small for that: the provider's refusal decides
		model = 0
	}
	pct, share := envvar.Int("ONLYBASH_AUTOCOMPACT_PCT_OVERRIDE")
	exact := share && pct > 0 && pct <= 100 || strings.TrimSpace(os.Getenv("ONLYBASH_AUTOCOMPACT_TOKENS")) != ""
	switch {
	case window <= 0:
		return 0
	case exact && model == 0:
		return window
	case exact:
		return min(window, room(model))
	case model > 0:
		window = min(window, model)
	}
	return room(window)
}

// KnownWindow is a model's context window as a run counts it:
// ONLYBASH_DISABLE_1M_CONTEXT holds it at 200,000 tokens.
func KnownWindow(window int) int {
	if envvar.Truthy("ONLYBASH_DISABLE_1M_CONTEXT") {
		return min(window, 200_000)
	}
	return window
}

// CompactWarm reports whether automatic compaction reuses the turn's request
// (PRD-057): ONLYBASH_COMPACT_METHOD, else the compactMethod setting, is
// "warm", and prompt caching is not turned off.
func CompactWarm(flag ...*Settings) bool {
	method := strings.ToLower(strings.TrimSpace(os.Getenv("ONLYBASH_COMPACT_METHOD")))
	if method != "warm" && method != "text" {
		st, err := LoadSettings(flag...)
		if err != nil {
			return false
		}
		method = st.CompactMethod
	}
	disabled, _ := PromptCachePolicy(flag...)
	return method == "warm" && !disabled
}

// ProviderSearch reports whether web_search asks the model provider (setting
// webSearch "provider").
func ProviderSearch(flag ...*Settings) bool {
	st, err := LoadSettings(flag...)
	return err == nil && st.WebSearch == "provider"
}

// CompactKeepTokens is how much of the newest conversation a compaction keeps
// word for word: ONLYBASH_COMPACT_KEEP_TOKENS, else the compactKeepTokens
// setting, else 0.
func CompactKeepTokens(flag ...*Settings) int {
	if v := strings.TrimSpace(os.Getenv("ONLYBASH_COMPACT_KEEP_TOKENS")); v != "" {
		if n, err := ParseTokens(v); err == nil {
			return n
		}
	}
	if st, err := LoadSettings(flag...); err == nil && st.CompactKeepTokens != nil {
		return max(0, *st.CompactKeepTokens)
	}
	return 0
}

// ParseTokens reads a token count such as "400000", "400k" or "1.5m".
func ParseTokens(s string) (int, error) {
	s = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, "_", "")))
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "k"):
		mult, s = 1e3, strings.TrimSuffix(s, "k")
	case strings.HasSuffix(s, "m"):
		mult, s = 1e6, strings.TrimSuffix(s, "m")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 || f*mult > math.MaxInt32 || math.IsNaN(f) {
		return 0, strconv.ErrSyntax
	}
	return int(f * mult), nil
}

// UnreadNumbers names the variables whose value should be a number and
// cannot be read, so that it counts as not set.
func UnreadNumbers() []string {
	names := envvar.Unread()
	for _, name := range []string{"ONLYBASH_AUTO_COMPACT_WINDOW", "ONLYBASH_AUTOCOMPACT_TOKENS", "ONLYBASH_COMPACT_KEEP_TOKENS", "ONLYBASH_MAX_OUTPUT_TOKENS"} {
		v := envvar.Get(name)
		off := name == "ONLYBASH_AUTOCOMPACT_TOKENS" && (strings.EqualFold(v, "off") || strings.EqualFold(v, "false"))
		if _, err := ParseTokens(v); err != nil && v != "" && !off {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// DefaultMaxOutputTokens caps a model reply when nothing names another cap.
const DefaultMaxOutputTokens = 128_000

// MaxOutputTokens is the per-reply output cap: ONLYBASH_MAX_OUTPUT_TOKENS,
// else the maxOutputTokens setting, else 128000. Like AutoCompactThreshold it
// reads the settings on every call, so a change reaches a running daemon.
func MaxOutputTokens(flag ...*Settings) int {
	if v := strings.TrimSpace(os.Getenv("ONLYBASH_MAX_OUTPUT_TOKENS")); v != "" {
		if n, err := ParseTokens(v); err == nil && n > 0 {
			return n
		}
	}
	if st, err := LoadSettings(flag...); err == nil && st.MaxOutputTokens > 0 {
		return st.MaxOutputTokens
	}
	return DefaultMaxOutputTokens
}

// CacheOffBy names the variable that turns prompt caching off, "" for none.
func CacheOffBy() string {
	for _, k := range []string{"DISABLE_PROMPT_CACHING", "ONLYBASH_DISABLE_PROMPT_CACHING"} {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" && v != "0" && !strings.EqualFold(v, "false") {
			return k
		}
	}
	return ""
}

// PromptCachePolicy reports whether prompt-caching hints are off and the
// cache TTL to request. DISABLE_PROMPT_CACHING (Claude Code's variable) or
// ONLYBASH_DISABLE_PROMPT_CACHING turn caching off; ONLYBASH_PROMPT_CACHE_TTL
// overrides the promptCacheTTL setting.
func PromptCachePolicy(flag ...*Settings) (disabled bool, ttl string) {
	defer func() {
		// Claude Code's ENABLE_PROMPT_CACHING_1H and FORCE_PROMPT_CACHING_5M.
		if envvar.Truthy("ENABLE_PROMPT_CACHING_1H") {
			ttl = "1h"
		}
		if envvar.Truthy("FORCE_PROMPT_CACHING_5M") {
			ttl = "5m"
		}
	}()
	disabled = CacheOffBy() != ""
	st, err := LoadSettings(flag...)
	if err == nil {
		if st.PromptCaching != nil && !*st.PromptCaching {
			disabled = true
		}
		ttl = st.PromptCacheTTL
	}
	if v := strings.TrimSpace(os.Getenv("ONLYBASH_PROMPT_CACHE_TTL")); v != "" {
		ttl = v
	}
	return disabled, ttl
}

// AutoCompactSettings reports the saved auto-compaction settings, ignoring
// ONLYBASH_AUTOCOMPACT_TOKENS: whether it is on, and the threshold it uses
// when on. envOverride is true when that variable decides instead.
func AutoCompactSettings(flag ...*Settings) (enabled bool, tokens int, envOverride bool) {
	enabled, tokens = true, DefaultAutoCompactTokens
	if st, err := LoadSettings(flag...); err == nil {
		if st.AutoCompact != nil {
			enabled = *st.AutoCompact
		}
		if st.AutoCompactTokens > 0 {
			tokens = st.AutoCompactTokens
		}
	}
	return enabled, tokens, strings.TrimSpace(os.Getenv("ONLYBASH_AUTOCOMPACT_TOKENS")) != ""
}

// compactWindow is the context window auto-compaction measures against:
// ONLYBASH_AUTO_COMPACT_WINDOW, else the autoCompactTokens setting, else
// the default threshold.
func compactWindow(flag ...*Settings) int {
	if w, err := ParseTokens(envvar.Get("ONLYBASH_AUTO_COMPACT_WINDOW")); err == nil && w > 0 {
		return w
	}
	if st, err := LoadSettings(flag...); err == nil && st.AutoCompactTokens > 0 {
		return st.AutoCompactTokens
	}
	return DefaultAutoCompactTokens
}

// CompactDisabled reports Claude Code's DISABLE_COMPACT: no compaction at
// all, /compact included.
func CompactDisabled() bool { return envvar.Truthy("DISABLE_COMPACT") }
