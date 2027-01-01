package skills

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/frontmatter"
	"github.com/jymchng/onlybash/internal/lazyregexp"
)

// Why a folder gives no skill, with what to do about it (card #541). Claude
// Code 2.1.355 leaves such folders out of /skills and says nothing.

// noSkillByDesign reports an entry of a skills folder that nobody means as a
// skill: what is hidden, what is shared between skills (_shared), and synced,
// where Claude Code keeps the skills of a claude.ai account.
func noSkillByDesign(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || strings.EqualFold(name, "synced")
}

// cannotRead puts the system's error about path into words.
func cannotRead(path string, err error) error {
	target, notLink := os.Readlink(path)
	var pe *fs.PathError
	switch {
	case notLink == nil && errors.Is(err, fs.ErrNotExist):
		return errs.Errorf("%s: a link to %s, which is not there. Correct or remove the link", path, target)
	case notLink == nil && errors.Is(err, syscall.ELOOP):
		return errs.Errorf("%s: a link that leads back to itself (by way of %s). Correct or remove the link", path, target)
	case errors.Is(err, fs.ErrPermission):
		return errs.Errorf("%s: %w. Give yourself the right to read it and its folder", path, fs.ErrPermission)
	case errors.As(err, &pe):
		return errs.Errorf("%s: cannot be read: %w", path, pe.Err)
	}
	return err
}

// noDocument says why dir has no SKILL.md, nil when it is no skill by design.
func noDocument(dir string) error {
	if noSkillByDesign(filepath.Base(dir)) {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // removed meanwhile
	} else if err != nil {
		return cannotRead(dir, err)
	}
	files, folders := 0, []string{}
	for _, e := range entries {
		switch name := e.Name(); {
		case name == FileName:
			return cannotRead(filepath.Join(dir, name), fs.ErrNotExist)
		case strings.EqualFold(name, FileName):
			return errs.Errorf("%s: %s must be called %s, in these letters. Rename it", dir, name, FileName)
		case strings.HasPrefix(name, "."):
		case e.IsDir():
			folders = append(folders, name)
		default:
			files++
		}
	}
	if files == 0 && len(folders) > 0 || holdsSkills(dir, folders) {
		return nil
	}
	return errs.Errorf("%s: no %s in this folder, so it is no skill. Write one, or remove the folder", dir, FileName)
}

// holdsSkills reports whether dir is a folder of skills, such as the copy of
// a repository with some: they are in its folders, or in those of its skills/.
func holdsSkills(dir string, folders []string) bool {
	for _, f := range folders {
		if isSkill(filepath.Join(dir, f)) {
			return true
		}
	}
	below := filepath.Join(dir, "skills")
	entries, _ := os.ReadDir(below)
	for _, e := range entries {
		if isSkill(filepath.Join(below, e.Name())) {
			return true
		}
	}
	return false
}

func isSkill(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, FileName))
	return err == nil
}

// headerField is a field of a header, such as "description: Deploy".
var headerField = lazyregexp.New(`^[A-Za-z_-]+:`)

// faults are what is wrong with a document that is a skill all the same. err
// is what parse said of its header.
func faults(doc string, meta map[string]string, body string, err error) (out []string) {
	lines := strings.Split(strings.TrimLeft(strings.TrimPrefix(doc, "\ufeff"), " \t\r\n"), "\n")
	switch {
	case errors.Is(err, frontmatter.ErrMissing):
		if strings.TrimSpace(lines[0]) == "---" && len(lines) > 1 && headerField.MatchString(lines[1]) {
			out = append(out, "the header is not read. The first line of the file must be --- and nothing else")
		}
	case err == nil && len(meta) == 0:
		for _, l := range lines[1:] {
			if l = strings.TrimSpace(l); strings.HasPrefix(l, "---") {
				break
			} else if l != "" && l[0] != '#' {
				out = append(out, "no field in the header can be read. Write each as name: value")
				break
			}
		}
	}
	switch {
	case strings.TrimSpace(body) == "":
		out = append(out, "no instructions below the header. Write there what to do")
	case len(body) > MaxBodyBytes:
		out = append(out, errs.Errorf("the instructions are longer than %d KiB, and the rest is left out. Move details into files beside it", MaxBodyBytes>>10).Error())
	}
	return out
}
