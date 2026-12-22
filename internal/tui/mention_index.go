package tui

// The @ file index (PRD-050). Every non-ignored file of the workspace, and
// the directories that hold them, can be mentioned: in a git work tree the
// list comes from `git ls-files` (tracked and untracked, honouring
// .gitignore and the excludes git knows), elsewhere from a walk that honours
// .gitignore files. Matching is fuzzy and ranked, so "@app.go" finds
// internal/tui/app.go among thousands of paths.

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/envvar"
)

// mentionFileLimit bounds the index (ONLYBASH_MENTION_MAX_FILES, default
// 100,000 paths).
func mentionFileLimit() int {
	if n, ok := envvar.Int("ONLYBASH_MENTION_MAX_FILES"); ok && n > 0 {
		return n
	}
	return 100_000
}

// workspaceFiles lists the files and directories an operator can mention, as
// workspace-relative slash paths (directories end in "/"), at most limit of
// them, shallower paths kept first when the tree is larger.
func workspaceFiles(root string, limit int) []string {
	if root == "" || limit <= 0 {
		return nil
	}
	files, ok := gitFiles(root)
	if !ok {
		files = walkFiles(root, limit*2)
	}
	if len(files) > limit {
		sort.SliceStable(files, func(i, j int) bool {
			return strings.Count(files[i], "/") < strings.Count(files[j], "/")
		})
		files = files[:limit]
	}
	dirs := map[string]bool{}
	for _, f := range files {
		for d := path.Dir(f); d != "." && d != "/" && !dirs[d]; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	out := make([]string, 0, len(files)+len(dirs))
	out = append(out, files...)
	for d := range dirs {
		out = append(out, d+"/")
	}
	sort.Strings(out)
	return out
}

// gitFiles asks git for the work tree's tracked and untracked, not ignored
// files. ok is false outside a git work tree or without git.
func gitFiles(root string) ([]string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", root, "ls-files", "-co", "--exclude-standard", "-z")
	out, err := cmd.Output()
	if err != nil {
		return nil, false
	}
	var files []string
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) > 0 {
			files = append(files, string(p))
		}
	}
	return files, true
}

// walkFiles lists files under root outside git, skipping dot directories,
// node_modules, vendor and what .gitignore files exclude.
func walkFiles(root string, limit int) []string {
	var files []string
	ignores := map[string]*gitignore{}
	ignored := func(rel string, dir bool) bool {
		// Rules of every .gitignore from the root down to the path's parent.
		parts := strings.Split(rel, "/")
		for i := 0; i < len(parts); i++ {
			base := strings.Join(parts[:i], "/")
			if g := ignores[base]; g != nil && g.match(strings.Join(parts[i:], "/"), dir) {
				return true
			}
		}
		return false
	}
	load := func(dirRel, abs string) {
		if data, err := os.ReadFile(filepath.Join(abs, ".gitignore")); err == nil {
			ignores[dirRel] = parseGitignore(string(data))
		}
	}
	load("", root)
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || ignored(rel, true) {
				return filepath.SkipDir
			}
			load(rel, p)
			return nil
		}
		if ignored(rel, false) {
			return nil
		}
		files = append(files, rel)
		if len(files) >= limit {
			return filepath.SkipAll
		}
		return nil
	})
	return files
}

// gitignore is the common subset of .gitignore: globs, "**", a leading "/"
// anchoring to the file's folder, a trailing "/" for directories only, and
// "!" re-including. The last matching rule wins.
type gitignore struct{ rules []ignoreRule }

type ignoreRule struct {
	pattern  string
	negate   bool
	dirOnly  bool
	anchored bool
}

func parseGitignore(text string) *gitignore {
	g := &gitignore{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r := ignoreRule{}
		if strings.HasPrefix(line, "!") {
			r.negate, line = true, line[1:]
		}
		line = strings.TrimRight(line, " ")
		if strings.HasSuffix(line, "/") {
			r.dirOnly, line = true, strings.TrimSuffix(line, "/")
		}
		if strings.HasPrefix(line, "/") {
			r.anchored, line = true, line[1:]
		} else if strings.Contains(line, "/") {
			r.anchored = true
		}
		r.pattern = line
		g.rules = append(g.rules, r)
	}
	return g
}

// match reports whether rel (relative to the .gitignore's folder) is
// ignored.
func (g *gitignore) match(rel string, dir bool) bool {
	out := false
	for _, r := range g.rules {
		if r.dirOnly && !dir {
			continue
		}
		var hit bool
		if r.anchored {
			hit = globMatch(r.pattern, rel)
		} else {
			hit = globMatch(r.pattern, path.Base(rel))
		}
		if hit {
			out = !r.negate
		}
	}
	return out
}

// globMatch is path.Match with "**" matching any number of folders.
func globMatch(pattern, name string) bool {
	if !strings.Contains(pattern, "**") {
		ok, _ := path.Match(pattern, name)
		return ok
	}
	parts := strings.SplitN(pattern, "**", 2)
	prefix, suffix := strings.TrimSuffix(parts[0], "/"), strings.TrimPrefix(parts[1], "/")
	segs := strings.Split(name, "/")
	for i := 0; i <= len(segs); i++ {
		head := strings.Join(segs[:i], "/")
		if prefix != "" {
			if ok, _ := path.Match(prefix, head); !ok {
				continue
			}
		}
		for j := i; j <= len(segs); j++ {
			tail := strings.Join(segs[j:], "/")
			if suffix == "" || globMatch(suffix, tail) {
				return true
			}
		}
	}
	return false
}

// fuzzyScore scores candidate against query: every query character must
// appear in order. Matches at the start of a path segment or word, runs of
// consecutive characters and matches in the base name score higher; shorter
// candidates win ties. A query with an upper-case letter matches case
// sensitively. ok is false when the query does not match.
func fuzzyScore(query, candidate string) (int, bool) {
	if query == "" {
		return 0, true
	}
	caseSensitive := strings.IndexFunc(query, unicode.IsUpper) >= 0
	if !isSubsequence(query, candidate, caseSensitive) {
		return 0, false
	}
	q, c := query, candidate
	if !caseSensitive {
		q, c = strings.ToLower(q), strings.ToLower(c)
	}
	base := strings.LastIndexByte(strings.TrimSuffix(c, "/"), '/') + 1
	// A query naming a path matches the whole path; otherwise the base name
	// is preferred, falling back to the whole path.
	if !strings.Contains(q, "/") {
		if s, ok := subseqScore(q, c[base:], 0, candidate[base:]); ok {
			return s + 1000 - len(candidate), true
		}
	}
	s, ok := subseqScore(q, c, base, candidate)
	if !ok {
		return 0, false
	}
	return s - len(candidate), true
}

// subseqScore greedily matches q in c (both normalised); orig is c before
// case folding, used to see word boundaries such as camelCase.
func subseqScore(q, c string, base int, orig string) (int, bool) {
	score, qi, prev := 0, 0, -2
	for ci := 0; ci < len(c) && qi < len(q); ci++ {
		if c[ci] != q[qi] {
			continue
		}
		bonus := 1
		if ci == 0 || strings.IndexByte("/_-. ", c[ci-1]) >= 0 {
			bonus += 8
		} else if ci < len(orig) && unicode.IsUpper(rune(orig[ci])) && unicode.IsLower(rune(orig[ci-1])) {
			bonus += 6
		}
		if prev == ci-1 {
			bonus += 5
		}
		if ci >= base {
			bonus += 2
		}
		score += bonus
		prev = ci
		qi++
	}
	if qi < len(q) {
		return 0, false
	}
	if strings.HasPrefix(c[base:], q) {
		score += 20
	}
	if c[base:] == q || strings.TrimSuffix(c[base:], path.Ext(c[base:])) == q {
		score += 40
	}
	return score, true
}

// isSubsequence is the cheap first test: every byte of q appears in c in
// order (ASCII case folded unless caseSensitive), with no allocation.
func isSubsequence(q, c string, caseSensitive bool) bool {
	qi := 0
	for ci := 0; ci < len(c) && qi < len(q); ci++ {
		a, b := c[ci], q[qi]
		if !caseSensitive {
			a, b = lowerASCII(a), lowerASCII(b)
		}
		if a == b {
			qi++
		}
	}
	return qi == len(q)
}
