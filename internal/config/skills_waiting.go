package config

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/filelist"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/skills"
)

// shownWaiting bounds the skills named in SkillsWaiting.
const shownWaiting = 5

// SkillsWaiting says which skills of folders below projectDir are not offered
// because the person has not trusted the repository; nil when there are none.
// It asks git for the files, so it is for lists that a person looks at, not
// for every turn.
func SkillsWaiting(ctx context.Context, projectDir string) error {
	if !UntrustedRepository(projectDir) || PluginOnly(LockSkills) {
		return nil
	}
	ctx, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	files, _ := filelist.Git(ctx, projectDir, ":(glob)**/.claude/skills/**", ":(glob)**/.onlybash/skills/**")
	var names []string
	for _, f := range files {
		parts := strings.Split(f, "/")
		// The first of them: a skill can hold an example of another.
		i := slices.IndexFunc(parts, func(p string) bool { return p == ".claude" || p == ".onlybash" })
		if i < 1 || len(parts) < i+3 || parts[i+1] != "skills" {
			continue // i is 0 for those of the folder itself, which count
		}
		name := path.Join(parts[:i+3]...)
		below := filepath.Join(projectDir, filepath.FromSlash(path.Join(parts[:i]...)))
		if slices.Contains(names, name) || !slices.Contains(memory.FoldersBelow(projectDir, filepath.Join(below, "x")), below) {
			continue
		}
		if _, err := os.Stat(filepath.Join(projectDir, filepath.FromSlash(name), skills.FileName)); err == nil {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	slices.Sort(names)
	more := ""
	if n := len(names) - shownWaiting; n > 0 {
		names, more = names[:shownWaiting], fmt.Sprintf(" and %d more", n)
	}
	return errs.Errorf("not offered, as you have not trusted this repository: %s%s. To trust it: %s", strings.Join(names, ", "), more, TrustCommand(projectDir))
}
