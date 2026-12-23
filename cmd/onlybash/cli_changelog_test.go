package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/changelog"
)

func TestNoteVersion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	for _, c := range []struct {
		name, file, current, from string
		first                     bool
	}{
		{"new installation", "", "0.8.1", "", false},
		{"same version", "keep", "0.8.1", "", false},
		{"update", "keep", "0.8.3", "0.8.1", true},
		{"second start", "keep", "0.8.3", "0.8.1", false},
		{"development build", "keep", "dev", "", false},
		{"unchanged by it", "keep", "0.8.3", "0.8.1", false},
		{"going back", "keep", "0.8.2", "", false},
		{"forward again", "keep", "0.8.3", "0.8.2", true},
		{"damaged", "{oops", "0.8.4", "", false},
		{"written again", "keep", "0.8.5", "0.8.4", true},
		{"nonsense version", `{"version":"x"}`, "0.8.5", "", false},
	} {
		if c.file == "" {
			_ = os.Remove(lastVersionPath())
		} else if c.file != "keep" {
			if err := os.WriteFile(lastVersionPath(), []byte(c.file), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if from, first := noteVersion(c.current); from != c.from || first != c.first {
			t.Errorf("%s: %q %v", c.name, from, first)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(home, "*.tmp")); len(left) > 0 {
		t.Errorf("left %v", left)
	}
	// It cannot be recorded: it must not be said at every start.
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, "missing"))
	if _, first := noteVersion("0.8.6"); first {
		t.Error("said without being recorded")
	}
}

func TestChangelogText(t *testing.T) {
	rels := changelog.Parse("## [0.8.3] - 2026-01-03\n### Fixed\n- **Three.** More.\n## [0.8.2] - 2026-01-02\n### Added\n- **Two.** More.\n## [0.8.1] - 2026-01-01\n### Added\n- **One.** More.\n")
	for _, c := range []struct {
		name, previous, one, since string
		all, brief                 bool
		want                       string
		not                        string
		ok                         bool
	}{
		{"since the update", "0.8.1", "", "", false, false, "Since 0.8.1: 1 feature, 1 fix\n\n0.8.3 · 2026-01-03\nFixed\n  - Three. More.\n\n0.8.2 · 2026-01-02", "One.", true},
		{"since", "0.8.1", "", "v0.8.2", false, true, "Since v0.8.2: 1 fix\n\n0.8.3 · 2026-01-03\nFixed\n  - Three.", "Two.", true},
		{"nothing since", "", "", "0.8.3", false, false, "Nothing is noted after 0.8.3; this is 0.8.3.", "Three", true},
		{"no update recorded", "", "", "", false, false, "The latest 3 releases (no update is recorded here yet", "Since", true},
		{"all", "0.8.2", "", "", true, false, "One. More.", "Since", true},
		{"one", "", "v0.8.2", "", false, false, "0.8.2 · 2026-01-02\nAdded\n  - Two. More.", "Three", true},
		{"unknown", "", "9.9.9", "", false, false, "no release notes for 9.9.9 in this build (0.8.3)", "Two", false},
	} {
		got, ok := changelogText(rels, "0.8.3", c.previous, c.one, c.since, c.all, c.brief, 60)
		if ok != c.ok || !strings.Contains(got, c.want) || strings.Contains(got, c.not) {
			t.Errorf("%s: %v\n%s", c.name, ok, got)
		}
	}
	if got, ok := changelogText(nil, "0.8.3", "", "", "", false, false, 60); ok || !strings.Contains(got, "https://github.com/") {
		t.Errorf("empty: %v %q", ok, got)
	}
}

func TestRunChangelogUsage(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	for args, want := range map[string]int{"--all": exitOK, "--since 0.8.150": exitOK, "": exitOK, "latest": exitUsage, "--since x": exitUsage, "--all 0.8.150": exitUsage, "0.0.99": exitError} {
		var out, errOut bytes.Buffer
		if got := runChangelog(strings.Fields(args), &out, &errOut); got != want {
			t.Errorf("%q: %d %s", args, got, errOut.String())
		}
		if (out.Len() > 0) != (want == exitOK) {
			t.Errorf("%q: %d bytes on stdout", args, out.Len())
		}
	}
}

// The notes come from the new binary; one that cannot tell gets a link.
func TestPrintUpdateNotes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	exe := filepath.Join(t.TempDir(), "new")
	run := func(script, from string) string {
		if err := os.WriteFile(exe, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		printUpdateNotes(context.Background(), exe, from, &out)
		return out.String()
	}
	if got := run(`echo "$@"`, "0.8.1"); got != "\nchangelog --brief --since 0.8.1\n\nonlybash changelog shows it in full.\n" {
		t.Errorf("%q", got)
	}
	t.Setenv("COLUMNS", "40")
	if got := run(`echo "$COLUMNS"`, "0.8.1"); !strings.HasPrefix(got, "\n40\n") {
		t.Errorf("width: %q", got)
	}
	if got := run("seq 100", "0.8.1"); !strings.HasSuffix(got, "\n40\n… 60 more lines. onlybash changelog shows it in full.\n") {
		t.Errorf("%q", got)
	}
	if got := run("exit 2", "0.8.1"); got != "What changed: https://github.com/jymchng/onlybash/releases\n" {
		t.Errorf("%q", got)
	}
	if got := run("echo no", "dev"); got != "" {
		t.Errorf("%q", got)
	}
}
