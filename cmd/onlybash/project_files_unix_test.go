//go:build unix

package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/filelist"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/pin"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Whatever a project's files are, looking at the project comes to an end:
// a file that is a pipe or a link to a device is not read.
func TestProjectFilesThatNeverEnd(t *testing.T) {
	kinds := map[string]func(path string) error{
		"pipe": func(path string) error { return syscall.Mkfifo(path, 0o600) },
		"link to a pipe": func(path string) error {
			pipe := filepath.Join(filepath.Dir(path), "pipe")
			if err := syscall.Mkfifo(pipe, 0o600); err != nil {
				return err
			}
			return os.Symlink(pipe, path)
		},
		"link to a device": func(path string) error { return os.Symlink("/dev/zero", path) },
	}
	for _, name := range []string{
		".onlybash/settings.json", ".onlybash/settings.local.json", ".claude/settings.json", ".claude/settings.local.json", ".mcp.json",
		"CLAUDE.md", "CLAUDE.local.md", "AGENTS.md", ".claude/CLAUDE.md", ".claude/rules/a.md", "sub/CLAUDE.md",
		".claude/agents/a.md", ".claude/skills/a/SKILL.md", ".claude/commands/a.md", ".claude/output-styles/a.md", ".claude/workflows/a.js",
		".gitignore", ".git", "run.sh",
	} {
		for kind, create := range kinds {
			for _, git := range []bool{false, true} {
				if git && name == ".git" || kind == "link to a device" && testing.Short() {
					continue
				}
				_, project := configHome(t)
				path := filepath.Join(project, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if git {
					for _, dir := range []string{".git/objects", ".git/refs"} {
						if err := os.MkdirAll(filepath.Join(project, dir), 0o755); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.WriteFile(filepath.Join(project, ".git/HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if err := create(path); err != nil {
					t.Fatal(err)
				}
				done := make(chan struct{})
				go func() { defer close(done); lookAt(project) }()
				select {
				case <-done:
				case <-time.After(20 * time.Second):
					var b strings.Builder
					_ = pprof.Lookup("goroutine").WriteTo(&b, 1)
					t.Fatalf("%s is a %s (git %v): still reading\n%s", name, kind, git, b.String())
				}
			}
		}
	}
}

// lookAt does what a start does before and right after the question about the
// folder, and what the commands about settings do.
func lookAt(project string) {
	_, _ = config.AskAboutFolder(project)
	_, _ = mayStart(project, false, nil, io.Discard)
	_, _ = config.LoadSettings()
	_ = config.DroppedSettings()
	_, _ = config.CheckFiles()
	_, _, _ = config.ProjectMemory(project)
	_, _ = config.InstructionIndex(context.Background(), project, memory.NewIndexer())
	_, _ = runtime.ProjectInstructions(context.Background(), project, nil, memory.Index{})
	_, _ = config.MCPEntries(project)
	_, _ = config.Plugins(project)
	_, _ = config.OutputStyles(project, nil)
	_ = config.ProjectKey(project)
	_ = hooks.LoadAll(project)
	_, _ = pin.HashFile(filepath.Join(project, "run.sh")) // what a server or a hook runs
	_ = filelist.Walk(context.Background(), project, 100, 100)
	_, _, _ = run("config", "check")
}
