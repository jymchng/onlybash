package skills

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/text/unicode/norm"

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

// Letters and digits of every alphabet, with the marks that belong to them.
var commandNameRE = lazyregexp.New(`^[\p{L}\p{Nd}][\p{L}\p{M}\p{Nd}._-]{0,63}$`)

// NormalName is name with each letter as one character where there is one for it:
// some systems store "ü" in a file's name as "u" and two dots, and the person
// types the one.
func NormalName(name string) string { return norm.NFC.String(name) }

// ValidCommandName reports whether each part of name, "name" or
// "folder:name", can stand in a command and a settings key.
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
			if name = NormalName(name); !ValidCommandName(name) {
				problems = append(problems, errs.Errorf("%s: invalid command name %q (letters, digits, . _ and -)", file, name))
				continue
			}
			sk, err := readSkill(file, r.Top)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) {
					err = cannotRead(file, err)
				}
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
