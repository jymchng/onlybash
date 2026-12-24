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
// and _KEY_PASSPHRASE itself, and that set-up is meant to work as it is.
package envvar

import (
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

// Int reads a non-negative integer; ok is false when unset or malformed.
func Int(name string) (int, bool) {
	v := strings.ReplaceAll(Get(name), "_", "")
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// Millis reads a duration given in milliseconds.
//
//go:noinline
func Millis(name string) (time.Duration, bool) {
	n, ok := Int(name)
	if !ok {
		return 0, false
	}
	return time.Duration(n) * time.Millisecond, true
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
