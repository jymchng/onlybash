// Package gitpatch reads the patches that git writes.
package gitpatch

import (
	"strconv"
	"strings"
)

// File is one changed file of a patch.
type File struct {
	Path           string
	Was            string // its old name
	State          string // new, deleted, renamed, binary …; "" when changed
	Binary         bool
	Kind           string    // link or submodule, whose lines are no text of a file
	Blobs          [2]string // the ids before and after, as long as git wrote them
	Added, Removed int
	Lines          []string // from the first @@ on
	Head           []string // before it
}

// Parse reads a git patch made with the prefixes a/ and b/.
func Parse(patch string) []File {
	var files []File
	var f *File
	oldLeft, newLeft := 0, 0 // lines the hunk still has
	for line := range strings.SplitSeq(strings.TrimSuffix(patch, "\n"), "\n") {
		if oldLeft > 0 || newLeft > 0 {
			f.Lines = append(f.Lines, line)
			switch {
			case strings.HasPrefix(line, "+"):
				f.Added++
				newLeft--
			case strings.HasPrefix(line, "-"):
				f.Removed++
				oldLeft--
			case !strings.HasPrefix(line, `\`): // "\ No newline at end of file"
				oldLeft, newLeft = oldLeft-1, newLeft-1
			}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "diff --git "); ok {
			files = append(files, File{Path: gitName(rest), Head: []string{line}})
			f = &files[len(files)-1]
			continue
		}
		if f == nil {
			continue
		}
		if strings.HasPrefix(line, "@@ ") {
			oldLeft, newLeft = hunkSize(line)
			f.Lines = append(f.Lines, line)
			continue
		}
		if len(f.Lines) > 0 {
			f.Lines = append(f.Lines, line)
			continue
		}
		f.Head = append(f.Head, line)
		if !strings.HasPrefix(line, "index ") && !strings.Contains(line, "mode ") {
		} else if strings.HasSuffix(line, " 120000") {
			f.Kind = "link"
		} else if strings.HasSuffix(line, " 160000") {
			f.Kind = "submodule"
		}
		switch {
		case strings.HasPrefix(line, "index "):
			ids, _, _ := strings.Cut(strings.TrimPrefix(line, "index "), " ")
			f.Blobs[0], f.Blobs[1], _ = strings.Cut(ids, "..")
		case strings.HasPrefix(line, "copy from "):
			f.Was, f.State = unquoteGit(strings.TrimPrefix(line, "copy from ")), "copied"
		case strings.HasPrefix(line, "copy to "):
			f.Path = unquoteGit(strings.TrimPrefix(line, "copy to "))
		case strings.HasPrefix(line, "new file"):
			f.State = "new"
		case strings.HasPrefix(line, "deleted file"):
			f.State = "deleted"
		case strings.HasPrefix(line, "Binary files "):
			f.State = strings.TrimPrefix(f.State+", binary", ", ")
			f.Binary = true
		case strings.HasPrefix(line, "rename from "):
			f.Was, f.State = unquoteGit(strings.TrimPrefix(line, "rename from ")), "renamed"
		case strings.HasPrefix(line, "rename to "):
			f.Path = unquoteGit(strings.TrimPrefix(line, "rename to "))
		case strings.HasPrefix(line, "+++ b/"), strings.HasPrefix(line, `+++ "b/`):
			f.Path = strings.TrimPrefix(unquoteGit(strings.TrimSuffix(strings.TrimPrefix(line, "+++ "), "\t")), "b/")
		case strings.HasPrefix(line, "old mode "):
			f.State = "mode"
		}
	}
	return files
}

// hunkSize reads "@@ -a,b +c,d @@".
func hunkSize(line string) (old, now int) {
	f := strings.Fields(line)
	if len(f) < 3 {
		return 0, 0
	}
	count := func(s string) int {
		_, n, ok := strings.Cut(s, ",")
		if !ok {
			return 1
		}
		i, _ := strconv.Atoi(n)
		return i
	}
	return count(f[1]), count(f[2])
}

// gitName is the file of "a/name b/name", both the same.
func gitName(s string) string {
	if strings.HasPrefix(s, `"`) {
		if q, err := strconv.QuotedPrefix(s); err == nil {
			return strings.TrimPrefix(unquoteGit(q), "a/")
		}
	}
	if n := len(s) / 2; len(s) > 5 {
		return strings.TrimPrefix(s[:n], "a/")
	}
	return s
}

func unquoteGit(s string) string {
	if strings.HasPrefix(s, `"`) {
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	}
	return s
}
