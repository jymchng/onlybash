package snapshot

// The changes of a conversation, or of one of its turns, as a git patch
// between two of its snapshots, for /diff. Changes made by commands count.

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/gitpatch"
)

// patchLimit bounds a patch in bytes.
const patchLimit = 2 << 20

// capped keeps the first bytes and ends the program that writes more.
type capped struct {
	b    strings.Builder
	full bool
}

func (c *capped) Write(p []byte) (int, error) {
	if room := patchLimit - c.b.Len(); len(p) > room {
		c.b.Write(p[:room])
		c.full = true
		return room, errors.New("enough")
	}
	return c.b.Write(p)
}

// CutPatch is a patch without its last file, which is not whole.
func CutPatch(patch string) string {
	if i := strings.LastIndex(patch, "\ndiff --git "); i >= 0 {
		return patch[:i+1]
	}
	return ""
}

// Patch is a git patch. Cut says that files at the end are missing, because
// it is too long; Sizes has the bytes of the binary files, by name.
type Patch struct {
	Text  string
	Cut   bool
	Sizes map[string]int64
	Root  string // the folder that the names start from
}

// Patch is what a task's runs changed, or with task "" what all kept turns of
// the session did, from before the first to after the last that ended.
func (m *Manager) Patch(ctx context.Context, session, task string) (*Patch, error) {
	recs, _, err := m.Records(session)
	if err != nil {
		return nil, err
	}
	var first, last *Record
	for _, r := range recs {
		if r.Kind != KindTurn || task != "" && !r.ofTask(task) || r.Before == "" || r.After == "" {
			continue
		}
		if first == nil || r.Store != first.Store || r.Project != first.Project {
			first = r // the folder the conversation is in now
		}
		last = r
	}
	if first == nil {
		if task == "" {
			return nil, unavailable("no turn of this conversation has a snapshot yet")
		}
		return nil, noRecord(len(recs) >= m.limits.Turns, len(recs))
	}
	if first.Before == last.After {
		return &Patch{}, nil
	}
	p, err := m.resolve(ctx, first.Project)
	if err != nil {
		return nil, err
	}
	s := m.store(first.Store)
	if p.Key != first.Store || !s.exists() {
		return nil, unavailable("the snapshots of this project were removed")
	}
	text, cut, err := s.patch(ctx, "-M", first.Before, last.After, p.Prefix)
	if err != nil {
		return nil, err
	}
	return &Patch{Text: text, Cut: cut, Sizes: s.binarySizes(ctx, text, last.After), Root: p.Root}, nil
}

// patch is the git patch between two trees, of path alone unless it is "".
func (s *store) patch(ctx context.Context, renames, a, b, path string) (patch string, cut bool, err error) {
	args := []string{"--git-dir=" + s.path, "-c", "core.quotePath=false", "diff-tree", "-r", "-p", renames, "--no-color", "--no-ext-diff", "--no-textconv", "--full-index",
		"--src-prefix=a/", "--dst-prefix=b/", a, b}
	if path != "" {
		args = append(args, "--", path)
	}
	c := gitCall{dir: s.path, args: args}
	s.mu.Lock()
	if s.alternes != "" {
		c.env = []string{"GIT_ALTERNATE_OBJECT_DIRECTORIES=" + quoteAlternate(s.alternes)}
	}
	s.mu.Unlock()
	cmd, stderr := s.m.command(ctx, c)
	var out capped
	cmd.Stdout = &out
	if err := cmd.Run(); out.full {
		return CutPatch(out.b.String()), true, nil
	} else if err != nil {
		if ctx.Err() != nil {
			return "", false, errs.Errorf("git diff-tree: %w", ctx.Err())
		}
		return "", false, &gitError{args: args, stderr: stderr.String(), err: err}
	}
	return out.b.String(), false, nil
}

// binarySizes are the sizes in tree of the binary files of a patch, which says
// nothing about them itself. Without them the files are only named.
func (s *store) binarySizes(ctx context.Context, patch, tree string) map[string]int64 {
	var args []string
	for _, f := range gitpatch.Parse(patch) {
		if f.Binary && !strings.Contains(f.State, "deleted") && len(args) < 500 {
			args = append(args, f.Path)
		}
	}
	if len(args) == 0 {
		return nil
	}
	out, _, err := s.call(ctx, "", true, nil, nil, append([]string{"ls-tree", "-r", "-l", "-z", "--full-tree", tree, "--"}, args...)...)
	if err != nil {
		return nil
	}
	sizes := map[string]int64{}
	for _, l := range splitZ(out) {
		about, name, _ := strings.Cut(l, "\t")
		if f := strings.Fields(about); len(f) == 4 {
			if n, err := strconv.ParseInt(f[3], 10, 64); err == nil {
				sizes[name] = n
			}
		}
	}
	return sizes
}
