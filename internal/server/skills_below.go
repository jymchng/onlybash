package server

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/filelist"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/skills"
)

// skillsBelow are the skills in folders below the start folder that a
// conversation has, since it used a file there.
type skillsBelow struct {
	mu        sync.Mutex
	start     string
	overrides map[string]string
	known     []skills.Skill // the names that are taken
	all       []skills.Skill
	folders   map[string]bool // read, as full paths
	problems  []error
	save      func(folder string)
}

// skillsBelow reads the skills of these folders; nil in a repository that the
// person does not trust, and without the source "project".
func (x *extensions) skillsBelow(dir, sources string, known []skills.Skill, flag *config.Settings, folders []string) *skillsBelow {
	if dir == "" || !sourceCounts(sources, config.SourceProject) || !config.TrustedRepository(dir) || config.PluginOnly(config.LockSkills) {
		return nil
	}
	overrides, err := config.SkillOverrides(dir, flag)
	if err != nil {
		return nil
	}
	start, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil
	}
	b := &skillsBelow{start: start, overrides: overrides, known: slices.Clone(known), folders: map[string]bool{}}
	for _, f := range folders {
		// The start folder can be another one by now, and the folder a link.
		if real, err := filepath.EvalSymlinks(f); err == nil && real == f && slices.Contains(memory.FoldersBelow(start, filepath.Join(f, "x")), f) {
			b.read(f)
		}
	}
	return b
}

// read adds the skills of a folder, if it has some.
func (b *skillsBelow) read(dir string) bool {
	rel, err := filepath.Rel(b.start, dir)
	name := filepath.ToSlash(rel)
	if err != nil || strconv.Quote(name) != `"`+name+`"` { // it stands in a list for the model
		return false
	}
	if slices.ContainsFunc(b.known, func(s skills.Skill) bool { return s.Added != "" && config.InFolders([]string{s.Added}, dir) }) {
		return false // --add-dir named it, so they are there
	}
	found, bad := skills.Below(b.start, name, b.known, b.overrides)
	if len(found)+len(bad) == 0 {
		return false
	}
	b.folders[dir] = true
	b.known, b.all, b.problems = append(b.known, found...), append(b.all, found...), append(b.problems, bad...)
	return true
}

// find are the skills of the folders between the start folder and the file at
// p, which the conversation has from now on; for "" all that it has.
func (b *skillsBelow) find(ctx context.Context, p string) (out []skills.Skill) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if p == "" {
		return slices.Clone(b.all)
	}
	for _, dir := range memory.FoldersBelow(b.start, p) {
		if !b.folders[dir] {
			_, err1 := os.Stat(filepath.Join(dir, ".onlybash", "skills"))
			_, err2 := os.Stat(filepath.Join(dir, ".claude", "skills"))
			if err1 != nil && err2 != nil || filelist.Ignored(ctx, b.start, dir) || !b.read(dir) {
				continue
			}
			if b.save != nil {
				b.save(dir)
			}
		}
		rel, _ := filepath.Rel(b.start, dir)
		for i := range b.all {
			if b.all[i].Folder == filepath.ToSlash(rel) {
				out = append(out, b.all[i])
			}
		}
	}
	return out
}

// addSkillFolder keeps a folder with the conversation.
func (e *Executor) addSkillFolder(sessionID, dir string) {
	e.changeSession(context.Background(), sessionID, func(s *core.Session) {
		if !slices.Contains(s.SkillFolders, dir) {
			s.SkillFolders = append(s.SkillFolders, dir)
		}
	})
}

func (s *Server) session(ctx context.Context, id string) (*core.Session, error) {
	return s.Store.GetSession(ctx, id)
}
