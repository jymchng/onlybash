// Package envvar reads OnlyBash's environment variables and describes how
// each of Claude Code's variables maps onto OnlyBash.
//
// Naming follows one rule. A Claude Code variable without a product prefix
// keeps its name (BASH_DEFAULT_TIMEOUT_MS, MCP_TIMEOUT, HTTPS_PROXY,
// ANTHROPIC_BASE_URL …). A CLAUDE_CODE_X or CLAUDE_X variable is read as
// ONLYBASH_X. The CLAUDE_CODE_* names themselves are not read: Claude Code
// exports some of them to the commands it runs, and they would leak into an
// OnlyBash started from inside Claude Code. The exceptions are the screen reader
// switch (ScreenReaderCC), which a person sets for each program, and the client
// certificate (internal/netenv): a company sets CLAUDE_CODE_CLIENT_CERT, _KEY
// and _KEY_PASSPHRASE itself, and that set-up is meant to work as it is. So
// are the switches for the clouds (CLAUDE_CODE_USE_BEDROCK; model.CloudSwitch).
package envvar

import (
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// Get returns a variable's trimmed value.
func Get(name string) string { return strings.TrimSpace(os.Getenv(name)) }

// Set reports whether a variable is set to a non-empty value.
func Set(name string) bool { return Get(name) != "" }

// Truthy reports whether a variable is on: set, and not 0, false, no or off.
func Truthy(name string) bool {
	switch strings.ToLower(Get(name)) {
	case "", "0", "false", "no", "off":
		return false
	}
	return true
}

// Falsy reports whether a variable is explicitly off (0, false, no, off).
func Falsy(name string) bool {
	switch strings.ToLower(Get(name)) {
	case "0", "false", "no", "off":
		return true
	}
	return false
}

// Int reads a non-negative whole number, also written as 64_000 or 2e3, as in
// Claude Code; ok is false when unset or malformed (see Unread).
func Int(name string) (int, bool) { return Number(Get(name)) }

// Number is Int for a value.
func Number(v string) (int, bool) {
	v = strings.ReplaceAll(v, "_", "")
	if n, err := strconv.Atoi(v); err == nil {
		return n, n >= 0
	}
	if v == "" || strings.Trim(v, "0123456789.eE+") != "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f != math.Trunc(f) || f > math.MaxInt32 {
		return 0, false
	}
	return int(f), true
}

// Digits is Int for a variable that Claude Code takes in plain digits only.
func Digits(name string) (int, bool) {
	if strings.Trim(Get(name), "0123456789") != "" {
		return 0, false
	}
	return Int(name)
}

// numbers are the variables read with Int, Digits or Millis.
var numbers = []string{
	MaxThinkingTokens, StructuredRetries, SpawnDepth, WebFetchCache, ToolConcurrency, MaxSubagents, ScreenReaderQuiet,
	"BASH_MAX_OUTPUT_LENGTH", "ONLYBASH_AUTOCOMPACT_PCT_OVERRIDE", "ONLYBASH_HISTORY_MAX_BYTES",
	"ONLYBASH_MAX_RETRIES", "ONLYBASH_MAX_TURNS", "ONLYBASH_MENTION_MAX_FILES",
	"ONLYBASH_SESSIONEND_HOOKS_TIMEOUT_MS", "ONLYBASH_STOP_HOOK_BLOCK_CAP", "ONLYBASH_TOOL_CONCURRENCY",
	"ONLYBASH_TOOL_OUTPUT_SPILL_MAX", "ONLYBASH_WORKFLOW_MAX_CONCURRENT_AGENTS", "API_TIMEOUT_MS",
	"BASH_DEFAULT_TIMEOUT_MS", "BASH_MAX_TIMEOUT_MS", "ONLYBASH_API_KEY_HELPER_TTL_MS", "ONLYBASH_CUSTOM_HEADERS_HELPER_TTL_MS", "ONLYBASH_AWS_CHAIN_RESOLVE_TIMEOUT_MS",
	"ONLYBASH_GATEWAY_MODEL_DISCOVERY_TIMEOUT_MS", "ONLYBASH_MAX_RETRY_WAIT_MS", "ONLYBASH_MCP_AUTO_BACKGROUND_MS",
	"ONLYBASH_AUTO_BACKGROUND_TIMEOUT_MS", "ONLYBASH_IDLE_COMPACT_MIN_TOKENS", "MCP_TIMEOUT", "MCP_TOOL_TIMEOUT", "MCP_CONNECT_TIMEOUT_MS",
	"MAX_MCP_OUTPUT_TOKENS", "ONLYBASH_REMOTE_IDLE_MS",
}

// Unread names the variables that should hold a number and hold something
// else, which counts as not set.
func Unread() (names []string) {
	for _, name := range numbers {
		read := Int
		if name == SpawnDepth || name == WebFetchCache || name == MaxSubagents {
			read = Digits
		}
		if _, ok := read(name); !ok && Set(name) {
			names = append(names, name)
		}
	}
	return names
}

// Millis reads a duration given in milliseconds.
//
//go:noinline
func Millis(name string) (time.Duration, bool) {
	n, ok := Int(name)
	if !ok {
		return 0, false
	}
	return time.Duration(min(n, math.MaxInt32)) * time.Millisecond, true
}

// First returns the first of names that is set, and its value.
//
//go:noinline
func First(names ...string) (string, string) {
	for _, n := range names {
		if v := Get(n); v != "" {
			return n, v
		}
	}
	return "", ""
}
