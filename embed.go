// Package onlybash is the root of the module: it only holds the changelog,
// which go:embed can read from this folder alone.
package onlybash

import _ "embed"

// Changelog is CHANGELOG.md of this build.
//
//go:embed CHANGELOG.md
var Changelog string
