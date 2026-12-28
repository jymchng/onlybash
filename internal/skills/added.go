package skills

import (
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// WithAdded adds the skills and commands of the folders that a person named
// with --add-dir or /add-dir (card #466), in that order. As in Claude Code
// one whose name is taken gets its folder's name before it, "cli:verify",
// and when that is taken, too, the folder above as well. A command whose name
// is taken is left out.
func WithAdded(found []Skill, folders []string) ([]Skill, []error) {
	var problems []error
	for _, dir := range folders {
		list, bad := Discover(Roots("", "", dir))
		problems = append(problems, bad...)
		for _, s := range list {
			s.Added = dir
			base := prefix(filepath.Base(dir))
			for _, name := range []string{s.Name, base + ":" + s.Name, prefix(filepath.Base(filepath.Dir(dir))) + "/" + base + ":" + s.Name} {
				had, taken := Find(found, name)
				if !taken {
					s.Name = name
					found = append(found, s)
					break
				}
				if s.File != "" || had.ID() == s.ID() { // --add-dir ~ names your own again
					break
				}
			}
		}
	}
	if len(folders) > 0 {
		sort.SliceStable(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	}
	return found, problems
}

// prefix is a folder's name as a word that can be typed.
func prefix(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '-'
	}, name)
}
