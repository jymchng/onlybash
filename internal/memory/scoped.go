package memory

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Instructions that load when a file they are for is used, as in Claude Code:
// rules with paths, and the instruction files and rules of the folders between
// the start directory and the file.

// Why a scoped file is loaded, as InstructionsLoaded hooks are told.
const (
	ReasonGlob   = "path_glob_match"
	ReasonNested = "nested_traversal"
)

// Scoped is an instruction file for a file that is used.
type Scoped struct {
	File   File
	Reason string
	Globs  []string // of a rule
}

// maxFolders bounds how deep below the start directory a file is looked at.
const maxFolders = 40

// For lists what is for the file at p, a full path with its links resolved,
// outermost first. named is the same file by another path, or "".
func (x Index) For(ctx context.Context, p, named string) (out []Scoped) {
	if x.Dir == "" {
		return nil
	}
	rules := func(list []Entry) {
		for i := range list {
			e := &list[i]
			if e.folder != "" && (matches(e.base, e.globs, p) || named != "" && matches(e.base, e.globs, named)) {
				f := e.File
				f.Scope = "Project"
				if strings.HasPrefix(e.Path, "/") || filepath.IsAbs(filepath.FromSlash(e.Path)) {
					f.Scope = "User"
				}
				out = append(out, Scoped{f, ReasonGlob, e.globs})
			}
		}
	}
	rules(x.Above)
	rules(x.Entries)
	for _, dir := range FoldersBelow(x.Dir, p) {
		if ctx.Err() != nil {
			break
		}
		for _, f := range folderFiles(dir) {
			if _, err := os.Lstat(f.Path()); err == nil && f.Path() != p {
				out = append(out, Scoped{File: f, Reason: ReasonNested})
			}
		}
		rules(ruleIndex(ctx, x.Dir, dir, ruleFolders, nil))
	}
	return out
}

// FoldersBelow are the folders between start and the file at p, start itself
// not included, outermost first, as far as they are the project's own.
func FoldersBelow(start, p string) (out []string) {
	rel, err := filepath.Rel(start, filepath.Dir(p))
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return nil
	}
	dir := start
	for i, part := range strings.Split(rel, string(filepath.Separator)) {
		dir = filepath.Join(dir, part)
		if i == maxFolders || othersFolder(part) {
			break
		}
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			break // another repository, which the person did not agree to
		}
		out = append(out, dir)
	}
	return out
}

// PathMatches reports whether paths, a frontmatter's list or string of
// patterns relative to base, names the file at p.
func PathMatches(base, paths, p string) bool {
	return matches(base, rulePaths(map[string]string{"paths": paths}), p)
}

// othersFolder reports a folder whose instructions are not the project's: of
// other people's code, and dot folders, which hold tools' copies.
func othersFolder(name string) bool {
	return strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" || name == "third_party"
}

// folderFiles are the instruction files that one folder of a project can
// have, and its rules for every task.
func folderFiles(dir string) (out []File) {
	for _, name := range []string{"AGENTS.md", "CLAUDE.md", ".claude/CLAUDE.md", "ONLYBASH.md", ".onlybash/ONLYBASH.md", "CLAUDE.local.md", "ONLYBASH.local.md"} {
		out = append(out, File{Root: dir, Name: filepath.FromSlash(name), Scope: "Project"})
		if name == ".claude/CLAUDE.md" {
			for _, folder := range ruleFolders {
				for _, rule := range wholeRules(dir, folder, nil) {
					out = append(out, File{Root: dir, Name: filepath.FromSlash(rule), Scope: "Project"})
				}
			}
		}
	}
	return out
}

// Limits of braces in the paths of one rule, as in Claude Code. A pattern
// beyond them counts as it is written.
const (
	maxBraces     = 1000
	maxBraceBytes = 4 << 20
)

// matches reports whether one of the patterns, relative to base, names p.
func matches(base string, globs []string, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return false
	}
	if rel = filepath.ToSlash(rel); runtime.GOOS == "windows" {
		rel = strings.ToLower(rel)
	}
	name := strings.Split(rel, "/")
	count, size := maxBraces, maxBraceBytes
	for _, g := range globs {
		all, ok := braces(g, count, size)
		if ok && len(all) > 1 {
			count -= len(all)
			for _, one := range all {
				size -= len(one)
			}
		}
		if slices.ContainsFunc(all, func(one string) bool { return globNames(one, name) }) {
			return true
		}
	}
	return false
}

// braces writes out the groups {a,b} of a pattern. ok is false, and the
// pattern alone returned, when that makes more than count patterns or size
// bytes.
func braces(pattern string, count, size int) (out []string, ok bool) {
	todo := []string{pattern}
	for len(todo) > 0 {
		p := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		before, choices, after := braceGroup(p)
		if choices == nil {
			out = append(out, p)
			size -= len(p)
		}
		for i := len(choices) - 1; i >= 0; i-- { // the first is next
			todo = append(todo, before+choices[i]+after)
		}
		if len(todo)+len(out) > max(1, count) || size < 0 || len(todo)*len(p) > maxBraceBytes {
			return []string{pattern}, false
		}
	}
	return out, true
}

// braceGroup splits a pattern at its first group with a comma.
func braceGroup(p string) (before string, choices []string, after string) {
	for open := 0; open < len(p); open++ {
		if p[open] == '\\' {
			open++
			continue
		}
		if p[open] != '{' {
			continue
		}
		depth, start := 0, open+1
		choices = nil
		for i := open; i < len(p); i++ {
			switch c := p[i]; {
			case c == '\\':
				i++
			case c == '{':
				depth++
			case c == ',' && depth == 1:
				choices, start = append(choices, p[start:i]), i+1
			case c == '}':
				if depth--; depth == 0 {
					if choices == nil {
						i = len(p) // {a} is no group
						break
					}
					return p[:open], append(choices, p[start:i]), p[i+1:]
				}
			}
		}
	}
	return p, nil, ""
}

// globNames matches a pattern of a rule with the parts of a path: ** is any
// number of folders, and one without a slash is for files at any depth.
func globNames(pattern string, name []string) bool {
	if runtime.GOOS == "windows" {
		pattern = strings.ToLower(pattern)
	}
	pattern = strings.TrimPrefix(pattern, "./")
	if rest, ok := strings.CutPrefix(pattern, "/"); ok {
		pattern = rest
	} else if !strings.Contains(pattern, "/") {
		pattern = "**/" + pattern
	}
	// reach[i] says that the parts so far match the first i of name.
	reach := make([]bool, len(name)+1)
	reach[0] = true
	for _, part := range strings.Split(pattern, "/") {
		if part == "**" {
			for i := 1; i <= len(name); i++ {
				reach[i] = reach[i] || reach[i-1]
			}
			continue
		}
		part = strings.ReplaceAll(part, "[!", "[^")
		for i := len(name); i > 0; i-- {
			ok := false
			if reach[i-1] {
				ok, _ = path.Match(part, name[i-1]) // one that cannot be read names nothing
			}
			reach[i] = ok
		}
		reach[0] = false
	}
	return reach[len(name)]
}
