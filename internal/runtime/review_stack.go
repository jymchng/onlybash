package runtime

// A stack: branches that stand on one another, each for a change of its own.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
)

// maxStack is how many branches of a stack are looked at.
const maxStack = 30

// stackPart is the change of one branch of a stack.
type stackPart struct {
	branch, on string
	diff       []string // git diff's arguments
	files      *diffFiles
}

// stackParent is the branch that name stands on, as git-town or Graphite wrote
// it down; "" when neither did.
func (g reviewGit) stackParent(name string) string {
	parent, _ := g.line("config", "--get", "git-town-branch."+name+".parent")
	if parent == "" {
		note, err := g.line("cat-file", "blob", "refs/branch-metadata/"+name)
		var graphite struct{ ParentBranchName string }
		if err == nil && json.Unmarshal([]byte(note), &graphite) == nil {
			parent = graphite.ParentBranchName
		}
	}
	if parent == name || !g.isBranch(parent) || g.commit(parent) == "" {
		return ""
	}
	return parent
}

// stackBelow are the branches from base up to top, both left out, the lowest
// first: by what git-town or Graphite wrote down, else those whose commits top
// has and base does not.
func (g reviewGit) stackBelow(base, top string) ([]string, error) {
	var below []string
	isBase := func(b string) bool { return b == base || b == strings.TrimPrefix(base, "origin/") }
	for b := g.stackParent(top); b != "" && !isBase(b) && b != top && !slices.Contains(below, b); b = g.stackParent(b) {
		if len(below) == maxStack {
			break
		}
		below = append([]string{b}, below...)
	}
	if len(below) > 0 {
		return below, nil
	}
	out, err := g.line("for-each-ref", "--merged="+top, "--no-merged="+base, "--format=%(refname:short) %(objectname)", "refs/heads")
	if err != nil {
		return nil, err
	}
	type found struct {
		name    string
		commits int
	}
	var list []found
	seen := []string{g.commit(top)}
	for _, l := range strings.Split(out, "\n") {
		name, id, _ := strings.Cut(l, " ")
		if name == "" || name == top || isBase(name) || slices.Contains(seen, id) || len(list) == 200 {
			continue // two names for one commit are one branch
		}
		seen = append(seen, id)
		n, err := g.line("rev-list", "--count", base+".."+id)
		if err != nil {
			return nil, err
		}
		count, _ := strconv.Atoi(n)
		list = append(list, found{name, count})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].commits < list[j].commits })
	for _, f := range list[max(0, len(list)-maxStack):] {
		// One beside the others, merged into top, is part of the branch above.
		if len(below) == 0 || g.isAncestor(below[len(below)-1], f.name) {
			below = append(below, f.name)
		}
	}
	return below, nil
}

func (g reviewGit) isAncestor(a, b string) bool {
	_, err := g.line("merge-base", "--is-ancestor", a, b)
	return err == nil
}

// stackScope makes s the branch top ("" for the current one) and those it
// stands on.
func (g reviewGit) stackScope(s *reviewScope, top string) error {
	current, err := g.line("symbolic-ref", "--quiet", "--short", "HEAD")
	if top == "" {
		if err != nil {
			return errors.New("--stack needs a branch, and none is checked out. Name one")
		}
		top = current
	}
	if !g.isBranch(top) || g.commit(top) == "" {
		return errs.Errorf("--stack takes a branch, and %s is none here with a commit", top)
	}
	base := g.defaultBranch()
	if base == "" {
		return errors.New("--stack needs a default branch to start from, and there is none")
	}
	below, err := g.stackBelow(base, top)
	if err != nil {
		return err
	}
	on := base
	for _, b := range append(below, top) {
		s.stack = append(s.stack, stackPart{branch: b, on: on, diff: []string{on + "..." + b}})
		on = b
	}
	if top == current {
		// The top one with what is not committed yet.
		last := &s.stack[len(s.stack)-1]
		from, err := g.line("merge-base", last.on, top)
		if err != nil {
			return errs.Errorf("%s and %s have no commit in common", last.on, top)
		}
		last.diff, s.worktree = []string{from}, true
	}
	names := make([]string, len(s.stack))
	for i, p := range s.stack {
		names[i] = p.branch
	}
	s.what = "the stack " + strings.Join(names, " ← ") + " on " + base
	if len(names) == 1 {
		s.what = "the changes of " + top + " since " + base + " (it stands on no other branch)"
	}
	if top == base {
		s.what = "the uncommitted changes of " + top + " (the default branch, so there is no stack)"
	}
	s.none = fmt.Sprintf("No changes to review: %s has nothing that %s does not have.", top, base)
	return nil
}
