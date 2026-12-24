#!/usr/bin/env bash
# changelog-cut.sh [VERSION] — turn CHANGELOG.md's [Unreleased] entries into
# the section of the release CI will tag next, leaving [Unreleased] empty.
#
# VERSION defaults to the next patch after the newest tag (what the CI
# "Tag and publish" job picks). Run it on dev before merging into main:
#   scripts/changelog-cut.sh && git commit -am "docs: changelog for vX.Y.Z"
#
# It also packs the releases into internal/changelog/releases.md.gz, which the
# binary shows in /changelog. After a change to an older section by hand, run
# scripts/changelog-cut.sh --pack (TestPackedReleases says so too).
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
pack() {
  awk '/^## \[[0-9]/{on=1} on' CHANGELOG.md | gzip -9n > internal/changelog/releases.md.gz
}
if [ "${1:-}" = --pack ]; then
  pack
  exit 0
fi
version="${1:-}"
if [ -z "$version" ]; then
  git fetch -q --tags origin 2>/dev/null || true
  last=$(git tag --sort=-v:refname | head -1)
  last=${last:-v0.0.0}
  IFS=. read -r major minor patch <<<"${last#v}"
  version="$major.$minor.$((patch + 1))"
fi
version="${version#v}"
if grep -q "^## \[$version\]" CHANGELOG.md; then
  echo "CHANGELOG.md already has a [$version] section" >&2
  exit 1
fi
# Entries between "## [Unreleased]" and the next "## " heading.
entries=$(awk '/^## \[Unreleased\]/{on=1;next} on&&/^## /{exit} on' CHANGELOG.md | sed '/^[[:space:]]*$/d')
if [ -z "$entries" ]; then
  echo "nothing under [Unreleased]" >&2
  exit 1
fi
today=$(date -u +%F)
awk -v v="$version" -v d="$today" '
  /^## \[Unreleased\]/ && !done { print; print ""; print "## [" v "] - " d; done=1; prev=""; next }
  /^## / && prev != "" { print "" }
  { print; prev=$0 }
' CHANGELOG.md > CHANGELOG.md.tmp && mv CHANGELOG.md.tmp CHANGELOG.md
pack
echo "CHANGELOG.md: [Unreleased] → [$version] - $today"
