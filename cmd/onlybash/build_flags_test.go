package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestReleaseFlags compares the flags of the Makefile, with which CI builds and
// measures, with those of .goreleaser.yml, with which a release is built: a
// size that CI allows is then the size that is shipped (PRD-036).
func TestReleaseFlags(t *testing.T) {
	root := filepath.Join("..", "..")
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	makefile, release := read("Makefile"), read(".goreleaser.yml")
	find := func(where, text, pattern string) string {
		m := regexp.MustCompile(pattern).FindStringSubmatch(text)
		if m == nil {
			t.Fatalf("%s: nothing matches %s", where, pattern)
		}
		return m[1]
	}

	const module = "github.com/jymchng/onlybash/"
	want := []string{"-trimpath"}
	packages := find("Makefile", makefile, `(?m)^NOT_INLINED := ((?:.*\\\n)*.*)$`)
	for _, p := range strings.Fields(strings.ReplaceAll(packages, "\\\n", " ")) {
		want = append(want, "-gcflags="+module+p+"=-l")
		// The compiler says nothing about a package that is not there.
		if files, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(p), "*.go")); len(files) == 0 {
			t.Errorf("NOT_INLINED in the Makefile: %s has no Go files; was it moved?", p)
		}
	}
	for _, p := range strings.Fields(strings.ReplaceAll(find("Makefile", makefile, `(?m)^NOT_INLINED_MODULES := ((?:.*\\\n)*.*)$`), "\\\n", " ")) {
		want = append(want, "-gcflags="+p+"=-l")
	}
	find("Makefile", makefile, `(?m)^(GOFLAGS_BUILD := -trimpath \$\(foreach p,\$\(NOT_INLINED\),-gcflags=`+regexp.QuoteMeta(module)+`\$\(p\)=-l\) \$\(foreach p,\$\(NOT_INLINED_MODULES\),-gcflags=\$\(p\)=-l\))$`)

	var got []string
	for _, l := range strings.Split(find(".goreleaser.yml", release, `(?m)^    flags:\n((?:      .*\n)+)`), "\n") {
		if flag, ok := strings.CutPrefix(strings.TrimSpace(l), "- "); ok {
			got = append(got, flag)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("flags of .goreleaser.yml:\n%s\nof the Makefile:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	strip := find("Makefile", makefile, `(?m)^STRIP \?= (.*)$`)
	link := strip + " " + find("Makefile", makefile, `(?m)^LDFLAGS := \$\(STRIP\) (.*?) ?-X `)
	if l := find(".goreleaser.yml", release, `(?m)^    ldflags:\n      - (.*?) ?-X `); l != link {
		t.Errorf("ldflags of .goreleaser.yml: %q, of the Makefile: %q", l, link)
	}

	// The others build with make.
	for name, use := range map[string]string{
		"scripts/binary-size.sh":   "make -s build",
		".github/workflows/ci.yml": "make -s build",
	} {
		text := read(name)
		if !strings.Contains(text, use) || strings.Contains(text, "-ldflags") || strings.Contains(text, "-gcflags") {
			t.Errorf("%s: build with %q, without flags of its own", name, use)
		}
	}
}
