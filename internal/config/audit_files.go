package config

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/memory"
)

// auditFiles collects Markdown files, each once and by its real path.
type auditFiles struct {
	files []string
	seen  map[string]bool // what add has walked, and the files
	left  int             // entries still looked at
}

// InstructionFiles are the files that tell a model what to do in dir, for
// /doctor prompt-audit: the project's up to the top of its repository, the
// person's own, and those in or at also. With only, it is the Markdown files
// below that folder.
func InstructionFiles(dir, only string, also []string) []string {
	a := auditFiles{seen: map[string]bool{}, left: 20_000}
	if only != "" {
		a.add("", only)
		return a.files
	}
	home, _ := os.UserHomeDir()
	folders := ProjectFolders(dir)
	for _, f := range folders {
		for _, d := range []string{"", ".onlybash", ".claude"} {
			a.setup(folders[len(folders)-1], filepath.Join(f, d), d != "")
		}
	}
	a.setup("", Home(), true)
	a.setup("", filepath.Join(home, ".claude"), true)
	for _, p := range append(also, filepath.Join(home, ".codex", "AGENTS.md")) {
		a.add("", p)
	}
	return a.files
}

// setup adds what folder has; a folder of settings has more than the
// instructions.
func (a *auditFiles) setup(top, folder string, settings bool) {
	names := "AGENTS.md CLAUDE.md ONLYBASH.md AGENTS.local.md CLAUDE.local.md ONLYBASH.local.md"
	if settings {
		names += " rules commands skills agents output-styles"
	}
	for _, n := range strings.Fields(names) {
		a.add(top, filepath.Join(folder, n))
	}
}

// add adds the file at path, or those below it. What a project has must lie
// in it, also through links: top is its folder, or "".
func (a *auditFiles) add(top, path string) {
	path, err := filepath.EvalSymlinks(path)
	if err != nil || a.seen[path] {
		return
	}
	if top != "" {
		if top, err = filepath.EvalSymlinks(top); err != nil || !memory.Within(top, path) {
			return
		}
	}
	a.seen[path] = true
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if a.left--; a.left < 0 {
			return fs.SkipAll
		}
		switch {
		case err != nil:
		case d.IsDir():
			if n := d.Name(); n == ".git" || n == "node_modules" {
				return fs.SkipDir
			}
		case d.Type()&fs.ModeSymlink != 0:
			a.add(top, p)
		case d.Type().IsRegular() && strings.EqualFold(filepath.Ext(p), ".md") && (p == path || !a.seen[p]):
			a.seen[p] = true
			a.files = append(a.files, p)
		}
		return nil
	})
}
