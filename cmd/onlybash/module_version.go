package main

import (
	"runtime/debug"
	"strings"
)

// versionOf is the version to show and to compare for updates. `go install
// ...@latest` sets none of the build's variables, but Go writes the module's
// version into the program. Only a release counts: a build of a commit in
// between stays "dev" (card #510).
func versionOf(built string, info *debug.BuildInfo) string {
	if built != "dev" || info == nil {
		return built
	}
	release, ok := strings.CutPrefix(info.Main.Version, "v")
	if !ok || strings.ContainsAny(release, "-+") {
		return built
	}
	return release
}
