package changelog

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

const sample = `# Changelog

Preamble with [Unreleased].

## [Unreleased]

## [1.2.0] - 2026-01-03

### Added
- **A thing.** It does this,
  and that; see [the docs](docs/x.md). (cards #1, #2)
  - one part
- Another. With more words. (card #3)

### Security
- **Safe` + "\x1b]0;evil\x07\x1b[2J\u202e" + `.** Yes.

## [1.1.0] - 2026-01-02

### Fixed
- **A bug.** Gone.

### Changed
- Words.

## [1.0.9]

- No section.
`

func TestParseAndLines(t *testing.T) {
	rs := Parse(sample)
	if len(rs) != 3 || rs[0].Version != "1.2.0" || rs[0].Date != "2026-01-03" || rs[2].Sections[0].Name != "Changed" {
		t.Fatalf("%+v", rs)
	}
	if got, want := strings.Join(Lines(rs[0], 80, false), "\n"), `Added
  - A thing. It does this, and that; see the docs.
    - one part
  - Another. With more words.
Security
  - Safe]0;evil[2J. Yes.`; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if got, want := strings.Join(Lines(rs[0], 80, true), "\n"), "Added\n  - A thing.\n  - Another.\nSecurity\n  - Safe]0;evil[2J."; got != want {
		t.Errorf("brief: %q", got)
	}
	if got := Summary(rs...); got != "2 features, 1 fix, 1 security fix, 2 other changes" {
		t.Error(got)
	}
	if got := Summary(); got != "" {
		t.Error(got)
	}
}

func TestBetween(t *testing.T) {
	rs := Parse(sample)
	for _, c := range []struct{ from, to, want string }{
		{"1.0.9", "1.2.0", "1.2.0 1.1.0"},
		{"v1.1.0", "v1.2.0", "1.2.0"},
		{"1.0.9", "1.1.0", "1.1.0"},
		{"1.2.0", "1.2.0", ""},
		{"1.2.0", "1.1.0", ""},
	} {
		var got []string
		for _, r := range Between(rs, c.from, c.to) {
			got = append(got, r.Version)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s..%s: %v, want %s", c.from, c.to, got, c.want)
		}
	}
}

// The changelog of this build: read whole, narrow, with nothing left of its
// markup that a terminal would act on.
func TestOwnChangelog(t *testing.T) {
	rs := Releases()
	if len(rs) < 100 {
		t.Fatalf("%d releases", len(rs))
	}
	for _, r := range rs {
		if Summary(r) == "" {
			t.Errorf("%s has nothing", r.Version)
		}
		for _, l := range Lines(r, 40, false) {
			if ansi.StringWidth(l) > 40 || strings.ContainsRune(l, 0x1b) || strings.Contains(l, "**") {
				t.Errorf("%s: %q", r.Version, l)
			}
		}
	}
}

// The binary shows the packed copy, so it has to be CHANGELOG.md's releases.
func TestPackedReleases(t *testing.T) {
	b, err := os.ReadFile("../../CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	i := regexp.MustCompile(`(?m)^## \[\d`).FindStringIndex(text)
	if i == nil {
		t.Fatal("CHANGELOG.md has no release")
	}
	if unpack() != text[i[0]:] {
		t.Error("releases.md.gz is not CHANGELOG.md's releases: run scripts/changelog-cut.sh --pack")
	}
}
