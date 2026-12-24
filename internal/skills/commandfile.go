package skills

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Commands: one Markdown file each, in a commands folder or below it. A
// plugin's commands/ (internal/plugins) follows the same rules for names.

// Bounds on one commands folder, which a link can lead anywhere.
const (
	maxCommands     = 1000
	maxCommandDepth = 8
)

var commandNameRE = lazyregexp.New(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidCommandName reports whether each part of name, "name" or
// "folder:name", can stand in a command, a settings key and a tool name.
func ValidCommandName(name string) bool {
	for _, s := range strings.Split(name, ":") {
		if !commandNameRE.MatchString(s) || strings.Contains(s, "..") || strings.Contains(s, "__") || strings.HasSuffix(s, ".") {
			return false
		}
	}
	return true
}

// CommandFileName is the name of the command in file, a slash path relative
// to the commands folder: frontend/component.md is frontend:component. ok is
// false for a file that is none.
func CommandFileName(file string) (name string, ok bool) {
	name, ok = strings.CutSuffix(file, ".md")
	return strings.ReplaceAll(name, "/", ":"), ok
}

func (r Root) commands() (found []Skill, problems []error) {
	files := 0
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		entries, err := os.ReadDir(filepath.Join(r.Dir, filepath.FromSlash(rel)))
		if err != nil {
			if rel != "" || !errors.Is(err, fs.ErrNotExist) {
				problems = append(problems, err)
			}
			return
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			rel := path.Join(rel, e.Name())
			file := filepath.Join(r.Dir, filepath.FromSlash(rel))
			name, ok := CommandFileName(rel)
			if e.IsDir() || !ok && e.Type()&fs.ModeSymlink != 0 {
				if fi, err := os.Stat(file); err != nil || !fi.IsDir() {
					continue
				}
				if depth == maxCommandDepth {
					problems = append(problems, errs.Errorf("%s: more than %d folders deep, not read", file, maxCommandDepth))
					continue
				}
				walk(rel, depth+1)
				continue
			}
			if !ok {
				continue
			}
			if files++; files > maxCommands {
				if files == maxCommands+1 {
					problems = append(problems, errs.Errorf("%s: only the first %d commands are read", r.Dir, maxCommands))
				}
				return
			}
			if !ValidCommandName(name) {
				problems = append(problems, errs.Errorf("%s: invalid command name %q (letters, digits, . _ and -)", file, name))
				continue
			}
			sk, err := readSkill(file, r.Top)
			if err != nil {
				problems = append(problems, err)
				continue
			}
			sk.Name, sk.Dir, sk.File = name, filepath.Dir(file), file // the header's name does not count here
			found = append(found, *sk)
		}
	}
	walk("", 1)
	return found, problems
}
