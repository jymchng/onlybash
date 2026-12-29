package runtime

import (
	"context"
	"maps"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// What a command changed in the files of the project (card #483), as Claude
// Code's bashEditDiffEnabled: for the person, and for PostToolUse hooks. The
// model does not get it.

const (
	changedLines     = 200 // of one command, for the person
	changedLineBytes = 400
	hookPatchBytes   = 256 << 10 // of one command, for hooks
)

// FileChanges is what a person sees of the files that a command changed.
type FileChanges struct {
	Files []ChangedFile `json:"files"`
	// More counts changed files that are not in Files.
	More int `json:"more,omitempty"`
	// Shared: another command ran in the project meanwhile.
	Shared bool `json:"shared,omitempty"`
}

// ChangedFile is one of them.
type ChangedFile struct {
	Path    string `json:"path"`            // from the project folder
	State   string `json:"state,omitempty"` // "created", "deleted" or ""
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
	// Lines are those of a patch from its first "@@" on, Cut how many more it has.
	Lines []string `json:"lines,omitempty"`
	Cut   int      `json:"cut,omitempty"`
}

// movesTreeRE is a git command that changes the files to those of another
// commit: what it changes is nobody's edit.
var movesTreeRE = lazyregexp.New(`(?:^|[\n;&|({]|\s)git(?:\s+-[cC]\s+\S+|\s+-\S+)*\s+(?:checkout|switch|stash|reset|restore|merge|rebase|pull|cherry-pick|revert|bisect|am)(?:\s|$|[;&|)])`)

// watchChanges looks at the files before a command; nil when nobody wants to
// know what it changes. What it returns is called when the command ended.
func (cfg *Config) watchChanges(ctx context.Context, command, dir string) func(context.Context) *snapshot.Changes {
	if cfg.FileChanges == nil {
		return nil
	}
	if !cfg.showsChanges() && !fileHooks(cfg, hooks.PostToolUse) {
		return nil
	}
	if readOnlyCommand(command, dir) {
		return nil
	}
	if movesTreeRE.MatchString(command) {
		return func(context.Context) *snapshot.Changes { return &snapshot.Changes{Skipped: true} }
	}
	return cfg.FileChanges(ctx, dir)
}

// showsChanges reports whether the person sees what a command changed.
func (cfg *Config) showsChanges() bool {
	if on := cfg.BashEditDiff; on != nil {
		return *on
	}
	mode := effectiveMode(cfg)
	return mode == core.PermAuto || mode == core.PermBypass
}

// changesFor is what hooks on Bash hear of the changes: they were looked at
// for hooks on Edit, too.
func (r *toolResult) changesFor(cfg *Config) *snapshot.Changes {
	if !cfg.showsChanges() {
		return nil
	}
	return r.changes
}

// shownChanges is c for the person; nil when there is nothing to see.
func shownChanges(cfg *Config, c *snapshot.Changes) *FileChanges {
	if c == nil || !cfg.showsChanges() || len(c.Files) == 0 {
		return nil
	}
	out := &FileChanges{More: c.More, Shared: c.Shared}
	left := changedLines
	for i := range c.Files {
		f := &c.Files[i]
		s := ChangedFile{Path: f.Name, Added: f.Added, Removed: f.Removed}
		if f.Created {
			s.State = "created"
		} else if f.Deleted {
			s.State = "deleted"
		}
		n := min(len(f.Lines), left)
		for _, l := range f.Lines[:n] {
			if len(l) > changedLineBytes {
				l = strings.ToValidUTF8(l[:changedLineBytes], "") + "…"
			}
			s.Lines = append(s.Lines, l)
		}
		s.Cut = len(f.Lines) - n
		left -= n
		out.Files = append(out.Files, s)
	}
	return out
}

// withEditDiff is a command's result with the changes as hooks get them, in
// the fields that Claude Code documents.
func withEditDiff(data map[string]any, c *snapshot.Changes) map[string]any {
	if c == nil {
		return data
	}
	d := map[string]any{}
	if len(c.Paths) > 0 {
		d["changedFiles"] = c.Paths
	}
	if len(c.Created) > 0 {
		d["createdFiles"] = c.Created
	}
	if len(c.Deleted) > 0 {
		d["deletedFiles"] = c.Deleted
	}
	room, more, unavailable := hookPatchBytes, c.More, c.Unavailable
	var files []map[string]any
	for i := range c.Files {
		f := &c.Files[i]
		size := 0
		for _, l := range f.Lines {
			size += len(l)
		}
		if size > room {
			more, unavailable = more+1, true
			continue
		}
		room -= size
		one := map[string]any{"filePath": f.Path, "hunks": hunks(f.Lines)}
		if f.Created {
			one["created"] = true
		}
		if f.Deleted {
			one["deleted"] = true
		}
		files = append(files, one)
	}
	if len(files) > 0 {
		d["files"] = files
	}
	if more > 0 {
		d["moreFiles"] = more
	}
	for name, on := range map[string]bool{"unavailable": unavailable, "skipped": c.Skipped, "shared": c.Shared} {
		if on {
			d[name] = true
		}
	}
	if len(d) == 0 || len(d) == 1 && c.Shared {
		return data // nothing changed
	}
	out := maps.Clone(data)
	if out == nil {
		out = map[string]any{}
	}
	out["bashEditDiff"] = d
	return out
}

// hunks reads the lines of a patch from its first "@@" on.
func hunks(lines []string) []map[string]any {
	out := []map[string]any{}
	var own []string
	end := func() {
		if len(out) > 0 {
			out[len(out)-1]["lines"] = own
		}
		own = []string{}
	}
	oldLeft, newLeft := 0, 0
	for _, l := range lines {
		if oldLeft <= 0 && newLeft <= 0 && strings.HasPrefix(l, "@@ ") {
			end()
			var at [4]int
			if f := strings.Fields(l); len(f) > 2 {
				at[0], at[1] = hunkSide(f[1])
				at[2], at[3] = hunkSide(f[2])
			}
			oldLeft, newLeft = at[1], at[3]
			out = append(out, map[string]any{"oldStart": at[0], "oldLines": at[1], "newStart": at[2], "newLines": at[3]})
			continue
		}
		if !strings.HasPrefix(l, "+") && !strings.HasPrefix(l, `\`) {
			oldLeft--
		}
		if !strings.HasPrefix(l, "-") && !strings.HasPrefix(l, `\`) {
			newLeft--
		}
		own = append(own, l)
	}
	end()
	return out
}

// hunkSide reads "-12,3" or "+12".
func hunkSide(s string) (start, lines int) {
	from, count, ok := strings.Cut(strings.TrimLeft(s, "+-"), ",")
	start, _ = strconv.Atoi(from)
	if lines = 1; ok {
		lines, _ = strconv.Atoi(count)
	}
	return start, lines
}
