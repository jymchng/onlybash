package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	onlybash "github.com/jymchng/onlybash"
	"github.com/jymchng/onlybash/internal/changelog"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/update"
)

func init() {
	subcommands["changelog"] = runChangelog
	subcommands["release-notes"] = runChangelog
}

// lastVersion is ~/.onlybash/last-version.json: the version whose terminal
// app ran last, and the one it was updated from.
type lastVersion struct {
	Version  string `json:"version"`
	Previous string `json:"previous,omitempty"`
}

func lastVersionPath() string { return filepath.Join(config.Home(), "last-version.json") }

// readLastVersion is empty when the file is missing or damaged: then nothing
// is known, which is no error.
func readLastVersion() (v lastVersion) {
	if data, err := os.ReadFile(lastVersionPath()); err == nil && json.Unmarshal(data, &v) != nil {
		return lastVersion{}
	}
	return v
}

// noteVersion records that current runs. It returns the version it was
// updated from, "" when that is not known, and whether this is the first
// start since. A new installation, a development build and a step back to an
// older version are no updates.
func noteVersion(current string) (from string, first bool) {
	if !update.Newer(current, "0.0.0") {
		return "", false
	}
	last := readLastVersion()
	if last.Version == current {
		return last.Previous, false
	}
	next := lastVersion{Version: current}
	if update.Newer(last.Version, "0.0.0") && update.Newer(current, last.Version) {
		next.Previous = last.Version
	}
	data, err := json.Marshal(next)
	if err == nil {
		tmp := fmt.Sprintf("%s.%d.tmp", lastVersionPath(), os.Getpid())
		if err = os.WriteFile(tmp, append(data, '\n'), 0o600); err == nil {
			err = os.Rename(tmp, lastVersionPath())
		}
		if err != nil {
			_ = os.Remove(tmp)
		}
	}
	// Not recorded: saying it now would say it at every start.
	return next.Previous, next.Previous != "" && err == nil
}

// recentReleases is how many releases are shown when nothing says since when.
const recentReleases = 5

// runChangelog is `onlybash changelog`, also `release-notes`: what changed
// since the version before, from the changelog in this binary.
func runChangelog(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("onlybash changelog", flag.ContinueOnError)
	fs.SetOutput(stderr)
	since := fs.String("since", "", "show the releases after this version")
	all := fs.Bool("all", false, "show every release")
	brief := fs.Bool("brief", false, "only the title of each change")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: onlybash changelog [--since VERSION | --all] [--brief] [VERSION]\n\n"+
			"What changed, newest first; without arguments, since the version you updated from.\nIt is part of the program and needs no network.\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	if fs.NArg() > 1 || *since != "" && (*all || fs.NArg() == 1) || *all && fs.NArg() == 1 {
		fs.Usage()
		return exitUsage
	}
	for _, v := range []string{*since, fs.Arg(0)} {
		if v != "" && !update.Newer(v, "0.0.0") {
			fmt.Fprintf(stderr, "onlybash: %q is not a version; write it as 0.8.150\n", v)
			return exitUsage
		}
	}
	text, ok := changelogText(changelog.Parse(onlybash.Changelog), version, readLastVersion().Previous, fs.Arg(0), *since, *all, *brief, notesWidth())
	if !ok {
		fmt.Fprintln(stderr, "onlybash: "+text)
		return exitError
	}
	fmt.Fprintln(stdout, text)
	return exitOK
}

// notesWidth is the terminal's width, at most 100 columns. In a pipe it is
// $COLUMNS, which `onlybash update` sets for the binary it asks.
func notesWidth() int {
	width, _, err := term.GetSize(os.Stdout.Fd())
	if err != nil {
		width, _ = strconv.Atoi(os.Getenv("COLUMNS"))
	}
	if width <= 0 || width > 100 {
		return 100
	}
	return width
}

// changelogText is what runChangelog prints; ok is false for an error.
func changelogText(rels []changelog.Release, current, previous, one, since string, all, brief bool, width int) (text string, ok bool) {
	if len(rels) == 0 {
		return "this build has no release notes. See https://github.com/" + update.Repo + "/releases", false
	}
	head := ""
	switch {
	case one != "":
		found := false
		for _, r := range rels {
			if r.Version == strings.TrimPrefix(one, "v") {
				rels, found = []changelog.Release{r}, true
				break
			}
		}
		if !found {
			return fmt.Sprintf("no release notes for %s in this build (%s). onlybash changelog --all lists every release it knows", one, current), false
		}
	case all:
	case since != "" || previous != "":
		from := since
		if from == "" {
			from = previous
		}
		if rels = changelog.Between(rels, from, rels[0].Version); len(rels) == 0 {
			return fmt.Sprintf("Nothing is noted after %s; this is %s.", from, current), true
		}
		head = fmt.Sprintf("Since %s: %s\n\n", from, changelog.Summary(rels...))
	default:
		n := min(recentReleases, len(rels))
		rels = rels[:n]
		head = fmt.Sprintf("The latest %d releases (no update is recorded here yet; --all shows every one):\n\n", n)
	}
	var b strings.Builder
	b.WriteString(head)
	for i, r := range rels {
		if i > 0 {
			b.WriteString("\n")
		}
		title := r.Version
		if r.Date != "" {
			title += " · " + r.Date
		}
		b.WriteString(title + "\n" + strings.Join(changelog.Lines(r, width, brief), "\n") + "\n")
	}
	return strings.TrimRight(b.String(), "\n"), true
}

// updateNotesLines is how much of the notes `onlybash update` prints.
const updateNotesLines = 40

// printUpdateNotes ends `onlybash update`: the titles of what changed since
// from. The notes are in the new binary at exe, so that one is asked.
func printUpdateNotes(ctx context.Context, exe, from string, stdout io.Writer) {
	if !update.Newer(from, "0.0.0") {
		return // a development build: no version to start from
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "changelog", "--brief", "--since", from)
	cmd.Env = append(os.Environ(), "COLUMNS="+strconv.Itoa(notesWidth()))
	out, err := cmd.Output()
	if err != nil {
		fmt.Fprintf(stdout, "What changed: https://github.com/%s/releases\n", update.Repo)
		return
	}
	fmt.Fprintln(stdout, "\n"+firstLines(strings.TrimRight(string(out), "\n"), updateNotesLines))
}

func firstLines(text string, n int) string {
	lines := strings.Split(text, "\n")
	if len(lines) <= n {
		return text + "\n\nonlybash changelog shows it in full."
	}
	return strings.Join(lines[:n], "\n") + fmt.Sprintf("\n… %d more lines. onlybash changelog shows it in full.", len(lines)-n)
}
