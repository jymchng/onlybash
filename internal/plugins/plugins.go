// Package plugins installs and reads plugins in Claude Code's format (and
// Codex's, where it is the same idea): a folder that bundles skills,
// commands, MCP servers, agents and hooks under one name, listed in a
// marketplace or fetched directly from a folder or a git repository.
//
// The rules that keep this safe:
//
//   - Fetching never runs anything from the plugin. Git objects are read, not
//     checked out, so no hook, filter or submodule is involved, and symlinks
//     are left out.
//   - A plugin loads only when installed.json, which only this package
//     writes, records that a person approved exactly these files. Settings
//     decide whether an approved plugin is on, never whether it is approved.
//   - Every file that was approved is checked against its hash before use.
//
// The package knows nothing about settings files; internal/config connects
// the two.
package plugins

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/skills"
)

// Limits on one plugin.
const (
	MaxFiles = 5000
	MaxBytes = 64 << 20
	// maxText bounds a manifest, configuration or prompt file.
	maxText = 1 << 20
)

// maxFetchBytes bounds what a git fetch may write to disk, and gitTimeout how
// long it may take; tests shorten them.
var (
	maxFetchBytes int64 = 512 << 20
	gitTimeout          = 2 * time.Minute
)

// DirectMarketplace is the part after "@" for a plugin installed from a
// folder or repository, and InlineMarketplace for one given with
// --plugin-dir. No marketplace may take these names.
const (
	DirectMarketplace = "local"
	InlineMarketplace = "inline"
)

// ValidName reports whether s can name a plugin, a marketplace or a
// component: it becomes a path element, a settings key and part of a tool
// name (where "__" separates server and tool).
func ValidName(s string) bool {
	return !strings.Contains(s, ":") && skills.ValidCommandName(s) && !strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII })
}

// ID is a plugin's identity: "name@marketplace".
func ID(name, marketplace string) string { return name + "@" + marketplace }

// SplitID parses "name@marketplace".
func SplitID(id string) (name, marketplace string, err error) {
	name, marketplace, ok := strings.Cut(id, "@")
	if !ok || !ValidName(name) || !ValidName(marketplace) {
		return "", "", errs.Errorf("invalid plugin id %q (want name@marketplace)", Clean(id))
	}
	return name, marketplace, nil
}

// Clean makes text from a plugin safe to show in a terminal: control and
// invisible formatting characters are written out, so a plugin cannot hide
// or repaint what a person is asked to approve.
func Clean(s string) string {
	var b calls.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteByte(' ')
		case unicode.IsControl(r), unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp), r == unicode.ReplacementChar:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
