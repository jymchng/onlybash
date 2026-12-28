package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/memory"
)

// ProjectMemory uses the same sources for the daemon, local runs and /memory.
// An empty projectDir enables user instructions only.
func ProjectMemory(projectDir string, flag ...*Settings) ([]memory.File, *memory.Notes, error) {
	userHome, _ := os.UserHomeDir()
	home, err := filepath.Abs(Home())
	if err != nil {
		return nil, nil, err
	}
	project, dirs := memory.Project(projectDir)
	files, skip := managedInstructions(), excludes(projectDir, flag)
	for _, f := range memory.Files(home, userHome, foldersAbove(project), dirs) {
		if !excluded(skip, f.Path()) {
			files = append(files, f)
		}
	}
	if project == "" || envvar.Truthy("ONLYBASH_DISABLE_AUTO_MEMORY") {
		return files, nil, nil
	}

	paths := withFlag(memorySettingsPaths(project, dirs), flag)
	enabled, base := true, filepath.Join(home, "projects")
	for i, path := range paths {
		s, err := readLayerOr(path, flag, readLayer)
		if err != nil {
			return files, nil, err
		}
		if s.AutoMemoryEnabled != nil {
			enabled = *s.AutoMemoryEnabled
		}
		// A repository may opt out. Filesystem locations come from the
		// operator's user or managed settings.
		if (i == 0 || i == len(paths)-1 || path == FlagPath) && s.AutoMemoryDirectory != "" {
			base = memoryBase(s.AutoMemoryDirectory)
			if !filepath.IsAbs(base) {
				return files, nil, errs.Errorf("%s: autoMemoryDirectory requires an absolute path", path)
			}
		}
	}
	if !enabled {
		return files, nil, nil
	}
	of := func(dir string) *memory.Notes {
		return &memory.Notes{Dir: filepath.Join(base, memory.Version(dir), "memory")}
	}
	notes := of(NotesProject(project))
	if own := of(project); own.Dir != notes.Dir {
		// Versions before had notes for each worktree.
		if err := notes.Adopt(own, filepath.Base(project)); err != nil {
			return files, notes, errs.Errorf("the notes of this worktree in %s could not be moved to those of the repository: %w", own.Dir, err)
		}
	}
	return files, notes, nil
}

// foldersAbove are the folders above a project whose instructions count,
// outermost first. Those of the main checkout do not for a worktree in it,
// which has its own copy of the same files.
func foldersAbove(project string) []string {
	if project == "" {
		return nil
	}
	above, main := memory.Above(project), NotesProject(project)
	if main == project {
		return above
	}
	return slices.DeleteFunc(above, func(dir string) bool { return memory.Within(main, dir) })
}

// NotesProject is the folder whose notes a checkout uses: its main checkout,
// or the bare repository of a worktree.
func NotesProject(checkout string) string {
	data, err := disk.ReadRegular(filepath.Join(checkout, ".git"), maxGitPointer)
	if err != nil {
		return checkout
	}
	common := commonFolder(checkout, string(data))
	if common == "" {
		return checkout
	}
	if filepath.Base(common) == ".git" {
		common = filepath.Dir(common)
	}
	if real, err := filepath.EvalSymlinks(common); err == nil {
		return real
	}
	return checkout
}

// memoryBase is the setting autoMemoryDirectory as a path.
func memoryBase(dir string) string {
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		if home, _ := os.UserHomeDir(); home != "" {
			return filepath.Join(home, rest)
		}
	}
	return dir
}

// memorySettingsPaths lists the settings files of a project run, lowest
// precedence first: user, repository root, start directory, managed.
func memorySettingsPaths(project string, dirs []string) []string {
	paths := []string{SettingsPath()}
	shared, local := projectSettingsPaths(project)
	paths = append(paths, shared, local)
	if dir := dirs[len(dirs)-1]; dir != project {
		shared, local := projectSettingsPaths(dir)
		paths = append(paths, shared, local)
	}
	return append(paths, ManagedSettingsPath())
}

// InstructionIndex lists the project's scoped instruction files that
// ProjectMemory does not load (PRD-067), for the daemon, local runs and
// /memory. It is empty without a project; instructionIndex: false keeps it
// out of the prompt.
func InstructionIndex(ctx context.Context, projectDir string, indexer *memory.Indexer, flag ...*Settings) (memory.Index, error) {
	project, dirs := memory.Project(projectDir)
	if project == "" || indexer == nil {
		return memory.Index{}, nil
	}
	enabled := true
	for _, path := range withFlag(memorySettingsPaths(project, dirs), flag) {
		s, err := readLayerOr(path, flag, readLayer)
		if err != nil {
			return memory.Index{}, err // it may hold the switch
		}
		if s.InstructionIndex != nil {
			enabled = *s.InstructionIndex
		}
	}
	index := indexer.Index(ctx, dirs)
	index.Dir, index.Unlisted = dirs[len(dirs)-1], !enabled // also when the search takes longer
	index.Above = memory.AboveRules(ctx, foldersAbove(project))
	if skip := excludes(projectDir, flag); len(skip) > 0 {
		out := func(e memory.Entry) bool { return excluded(skip, e.File.Path()) }
		index.Entries = slices.DeleteFunc(slices.Clone(index.Entries), out)
		index.Above = slices.DeleteFunc(index.Above, out)
	}
	return index, nil
}

// ExcludedInstructions reports the files that claudeMdExcludes leaves out; nil
// for none.
func ExcludedInstructions(projectDir string, flag ...*Settings) func(path string) bool {
	skip := excludes(projectDir, flag)
	if len(skip) == 0 {
		return nil
	}
	return func(path string) bool { return excluded(skip, path) }
}

// SetProjectAutoMemory records the operator's toggle in project-local settings.
func SetProjectAutoMemory(projectDir string, enabled bool) error {
	_, dirs := memory.Project(projectDir)
	if len(dirs) == 0 {
		return errs.Errorf("no project directory for auto memory")
	}
	_, local := projectSettingsPaths(dirs[len(dirs)-1])
	return setSettingAt(local, "autoMemoryEnabled", fmt.Sprint(enabled))
}

// InstructionImports says what the instruction files of a run in projectDir
// may import with @path.
func InstructionImports(projectDir string) memory.Imports {
	im := memory.Imports{Refuse: refuseOwnFile}
	if _, dirs := memory.Project(projectDir); len(dirs) > 0 {
		im.Dir = dirs[len(dirs)-1]
		if store, _, err := readFolderTrusts(); err == nil {
			if f := store.find(importsFolder(im.Dir)); f != nil && f.OutsideImports != nil {
				im.Outside, im.Declined = *f.OutsideImports, !*f.OutsideImports
			}
		}
	}
	return im
}

// AnswerOutsideImports records whether instruction files of the project may
// import files from outside the folder a run starts in.
func AnswerOutsideImports(projectDir string, yes bool) error {
	_, dirs := memory.Project(projectDir)
	if len(dirs) == 0 {
		return errs.Errorf("%s is not a folder", projectDir)
	}
	return changeFolderTrust(importsFolder(dirs[len(dirs)-1]), func(f *folderTrust) { f.OutsideImports = &yes })
}

// importsFolder is what the answer about imports is kept under: the
// repository, as for trust in it, else the folder.
func importsFolder(dir string) string {
	if r := repositoryOf(dir); r.folder != "" {
		return r.folder
	}
	return dir
}

// refuseOwnFile keeps OnlyBash's keys, settings and sessions out of prompts:
// only notes may be imported from its folder, whatever link leads there.
func refuseOwnFile(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".md", ".txt":
		return ""
	}
	home, err := os.Stat(Home())
	if err != nil {
		return ""
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		// Compared as files: a name can be spelled in several ways.
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, home) {
			return "one of OnlyBash's own files"
		}
		if filepath.Dir(dir) == dir {
			return ""
		}
	}
}
