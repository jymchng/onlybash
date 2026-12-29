package filelist

// The @ file index (PRD-050), for the terminal and for the browser UI. Every
// file that is not ignored, and the directories that hold them, can be
// mentioned: in a git work tree the list comes from `git ls-files` (tracked
// and untracked, honouring .gitignore and the excludes git knows), elsewhere
// from a walk that honours .gitignore files. Matching is fuzzy and ranked, so
// "@app.go" finds internal/tui/app.go among thousands of paths.

import (
	"context"
	"path"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/envvar"
)

// MentionLimit bounds the index (ONLYBASH_MENTION_MAX_FILES, default
// 100,000 paths).
func MentionLimit() int {
	if n, ok := envvar.Int("ONLYBASH_MENTION_MAX_FILES"); ok && n > 0 {
		return n
	}
	return 100_000
}

// Mentionable lists the files and directories an operator can mention, as
// workspace-relative slash paths (directories end in "/"), at most limit of
// them, shallower paths kept first when the tree is larger.
func Mentionable(root string, limit int, ignored bool) []string {
	if root == "" || limit <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	files, ok := Git(ctx, root)
	if ignored { // respectGitignore: false
		files = All(ctx, root, limit*2)
	} else if !ok {
		files = Walk(context.Background(), root, limit*2, 0)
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

// Best are at most n of files that fit query and that keep takes, the best
// first; without a query the first ones. What a session writes for itself is
// nothing that a person mentions.
func Best(files []string, query string, n int, keep func(string) bool) []string {
	type scored struct {
		path  string
		score int
	}
	var hits []scored
	var out []string
	for _, p := range files {
		if strings.HasPrefix(p, "data/") || strings.HasSuffix(p, ".log") {
			continue
		}
		if query == "" {
			if len(out) == n {
				break
			}
			if keep(p) {
				out = append(out, p)
			}
		} else if score, ok := Score(query, p); ok {
			hits = append(hits, scored{p, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
	for _, h := range hits {
		if len(out) == n {
			break
		}
		if keep(h.path) {
			out = append(out, h.path)
		}
	}
	return out
}

// Score scores candidate against query: every query character must
// appear in order. Matches at the start of a path segment or word, runs of
// consecutive characters and matches in the base name score higher; shorter
// candidates win ties. A query with an upper-case letter matches case
// sensitively. ok is false when the query does not match.
func Score(query, candidate string) (int, bool) {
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

func lowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		b += 'a' - 'A'
	}
	return b
}
