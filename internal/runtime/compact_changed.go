package runtime

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/model"
)

// The files changed last stand by name after a summary, as Claude Code
// documents it. Any program can change a file here, so what a command does is
// not worked out: its words that name a file are looked up on the disk, and
// those changed since the conversation began count.

const (
	carriedChanged = "changed"
	// maxChanged is Claude Code's number.
	maxChanged = 5
	// maxLookedUp bounds the files asked about for one summary.
	maxLookedUp = 5000
)

var (
	pathWord = lazyregexp.New(`[\pL\pN_.~/\\:@+-]+`)
	cdWord   = lazyregexp.New(`(?:^|[;&|(\s])cd\s+["']?([^\s"';&|)]+)`)
)

// changedFiles are the files that the entries' calls name and that were
// changed since the first entry, the one changed last at the end: relative
// inside folder, else absolute. Files named by an earlier summary count too.
func changedFiles(entries []TranscriptEntry, folder string) []string {
	if folder == "" || len(entries) == 0 {
		return nil
	}
	type changed struct {
		path string
		at   time.Time
	}
	var found []changed
	home, _ := os.UserHomeDir()
	seen := map[string]bool{}
	look := func(p string, since time.Time) {
		p = filepath.Clean(p)
		if seen[p] || len(seen) >= maxLookedUp {
			return
		}
		seen[p] = true
		if !ownFile(p, folder, home) {
			return
		}
		if fi, err := os.Lstat(p); err == nil && fi.Mode().IsRegular() && fi.ModTime().After(since) {
			found = append(found, changed{p, fi.ModTime()})
		}
	}
	began := entries[0].Timestamp
	for _, e := range entries {
		for _, p := range e.Carried {
			if p.Kind == carriedChanged {
				for line := range strings.Lines(e.carriedText(p)) {
					if name := strings.TrimPrefix(strings.TrimSpace(line), "- "); name != "" {
						look(pathIn(folder, name), time.Time{})
					}
				}
			}
		}
	}
	for _, e := range slices.Backward(entries) { // the newest first, should there be too many
		if began.IsZero() || e.Role != model.RoleAssistant {
			continue
		}
		for _, c := range e.ToolCalls {
			text := callText(c.Arguments)
			dirs := []string{folder}
			for _, m := range cdWord.FindAllStringSubmatch(text, 20) {
				dirs = append(dirs, pathIn(folder, expandHome(m[1])))
			}
			for _, w := range pathWord.FindAllString(text, -1) {
				w = strings.TrimRight(w, ".:")
				if !strings.ContainsAny(w, "./") && len(w) < 3 {
					continue
				}
				for _, d := range dirs {
					look(pathIn(d, expandHome(w)), began)
				}
			}
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].at.Before(found[j].at) })
	var out []string
	for _, f := range found[max(0, len(found)-maxChanged):] {
		if rel, err := filepath.Rel(folder, f.path); err == nil && within(folder, f.path) {
			f.path = rel
		}
		out = append(out, filepath.ToSlash(f.path))
	}
	return out
}

// callText is what a call's arguments say, without JSON's marks.
func callText(args string) string {
	var fields map[string]any
	if json.Unmarshal([]byte(args), &fields) != nil {
		return ""
	}
	var b strings.Builder
	for _, v := range fields {
		if text, ok := v.(string); ok {
			b.WriteString(text + "\n")
		}
	}
	return b.String()
}

func pathIn(folder, name string) string {
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(folder, name)
}

// ownFile reports whether a file is work and not a by-product: in the folder,
// or in the home folder outside the temporary one, and in no folder of git or
// OnlyBash.
func ownFile(p, folder, home string) bool {
	if !within(folder, p) && (home == "" || !within(home, p) || within(os.TempDir(), p)) {
		return false
	}
	return !slices.ContainsFunc(strings.Split(filepath.ToSlash(p), "/"), func(s string) bool { return s == ".git" }) &&
		!strings.Contains(filepath.ToSlash(p), "/.onlybash/sessions/")
}
