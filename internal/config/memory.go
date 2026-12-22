package config

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/memory"
)

// ProjectMemory uses the same sources for the daemon, local runs and /memory.
// An empty projectDir enables user instructions only.
func ProjectMemory(projectDir string) ([]memory.File, *memory.Notes, error) {
	userHome, _ := os.UserHomeDir()
	home, err := filepath.Abs(Home())
	if err != nil {
		return nil, nil, err
	}
	project, dirs := memory.Project(projectDir)
	files := memory.Files(home, userHome, dirs)
	if project == "" || envvar.Truthy("ONLYBASH_DISABLE_AUTO_MEMORY") {
		return files, nil, nil
	}

	paths := memorySettingsPaths(project, dirs)
	enabled, base := true, filepath.Join(home, "projects")
	for i, path := range paths {
		s, err := readSettings(path)
		if err != nil {
			return files, nil, err
		}
		if s.AutoMemoryEnabled != nil {
			enabled = *s.AutoMemoryEnabled
		}
		// A repository may opt out. Filesystem locations come from the
		// operator's user or managed settings.
		if (i == 0 || i == len(paths)-1) && s.AutoMemoryDirectory != "" {
			base = s.AutoMemoryDirectory
			if rest, ok := strings.CutPrefix(base, "~/"); ok && userHome != "" {
				base = filepath.Join(userHome, rest)
			}
			if !filepath.IsAbs(base) {
				return files, nil, fmt.Errorf("%s: autoMemoryDirectory requires an absolute path", path)
			}
		}
	}
	if !enabled {
		return files, nil, nil
	}
	return files, &memory.Notes{Dir: filepath.Join(base, memory.Version(project), "memory")}, nil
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
// /memory. It is empty without a project or with instructionIndex: false.
func InstructionIndex(ctx context.Context, projectDir string, indexer *memory.Indexer) (memory.Index, error) {
	project, dirs := memory.Project(projectDir)
	if project == "" || indexer == nil {
		return memory.Index{}, nil
	}
	enabled := true
	for _, path := range memorySettingsPaths(project, dirs) {
		s, err := readSettings(path)
		if err != nil {
			return memory.Index{}, err // it may hold the switch
		}
		if s.InstructionIndex != nil {
			enabled = *s.InstructionIndex
		}
	}
	if !enabled {
		return memory.Index{}, nil
	}
	return indexer.Index(ctx, dirs), nil
}

// SetProjectAutoMemory records the operator's toggle in project-local settings.
func SetProjectAutoMemory(projectDir string, enabled bool) error {
	_, dirs := memory.Project(projectDir)
	if len(dirs) == 0 {
		return fmt.Errorf("no project directory for auto memory")
	}
	_, local := projectSettingsPaths(dirs[len(dirs)-1])
	return setSettingAt(local, "autoMemoryEnabled", fmt.Sprint(enabled))
}
