package snapshot

// The changes of a conversation, or of one of its turns, as a git patch
// between two of its snapshots, for /diff. Changes made by commands count.

import (
	"context"
	"errors"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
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

// Patch is what a task's runs changed, or with task "" what all kept turns of
// the session did, from before the first to after the last that ended. cut
// says that files at the end are missing, because the patch is too long.
func (m *Manager) Patch(ctx context.Context, session, task string) (patch string, cut bool, err error) {
	recs, _, err := m.Records(session)
	if err != nil {
		return "", false, err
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
			return "", false, unavailable("no turn of this conversation has a snapshot yet")
		}
		return "", false, noRecord(len(recs) >= m.limits.Turns, len(recs))
	}
	if first.Before == last.After {
		return "", false, nil
	}
	p, err := m.resolve(ctx, first.Project)
	if err != nil {
		return "", false, err
	}
	s := m.store(first.Store)
	if p.Key != first.Store || !s.exists() {
		return "", false, unavailable("the snapshots of this project were removed")
	}
	return s.patch(ctx, "-M", first.Before, last.After, p.Prefix)
}

// patch is the git patch between two trees, of path alone unless it is "".
func (s *store) patch(ctx context.Context, renames, a, b, path string) (patch string, cut bool, err error) {
	args := []string{"--git-dir=" + s.path, "-c", "core.quotePath=false", "diff-tree", "-r", "-p", renames, "--no-color", "--no-ext-diff", "--no-textconv",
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
