package runtime

import (
	"os"
	"path/filepath"
	goruntime "runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// --restricted: the run has only the tools of the lists below, and its file
// tools stay in the working folders in every permission mode.

// RestrictedKey is the task metadata ("true") of a restricted run.
const RestrictedKey = "restricted"

var (
	// restrictedTools need no name in --tools. A tool that is made later is on
	// no list, so a restricted run does not get it by itself.
	restrictedTools = []string{"read", viewImageName, "write", "edit", "transcript", "todo_write", "task", "ask_user_question",
		"exit_plan_mode", "enter_plan_mode", "finish", structuredToolName, mcpToolName, resourcesName}
	// restrictedIfNamed are offered when --tools names them; the last two come
	// with bash.
	restrictedIfNamed = []string{"bash", "web_fetch", "web_search"}
	withBash          = []string{"shell_output", "kill_shell"}
)

// NamesTool reports whether a --tools list names a tool itself.
func NamesTool(spec, tool string) bool {
	return namesTool(strings.FieldsFunc(spec, func(c rune) bool { return c == ',' || c == ' ' || c == '\n' }), tool)
}

func restrictTools(r *toolRegistry, spec string) {
	for _, tool := range append([]string(nil), r.order...) {
		switch {
		case strings.HasPrefix(tool, "mcp__"), slices.Contains(restrictedTools, tool),
			slices.Contains(restrictedIfNamed, tool) && NamesTool(spec, tool),
			slices.Contains(withBash, tool) && NamesTool(spec, "bash"):
		default:
			r.remove(tool)
		}
	}
}

// restrictedFile is where a path of a file tool leads, its links followed: the
// folder it has to stay in and the path below it. It is refused outside the
// working folders, and for writing where a file would start a program later or
// change what OnlyBash allows.
func (cfg *Config) restrictedFile(path string, write bool) (root, rel string, err error) {
	real := followLinks(path, 0)
	roots := append([]string{cfg.Workspace}, cfg.ExtraDirs...)
	if !write && cfg.StateDir != "" {
		roots = append(roots, filepath.Join(cfg.StateDir, "tool-output"))
	}
	for _, dir := range roots {
		if dir == "" {
			continue
		}
		dir = followLinks(dir, 0)
		rel, err := filepath.Rel(dir, real)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		if write && startsLater(rel) {
			return "", "", errs.Errorf("--restricted does not let %s be written: git, OnlyBash or Claude Code take settings or programs from there", path)
		}
		return dir, rel, nil
	}
	return "", "", errs.Errorf("%s is outside the working folders, and --restricted keeps the file tools in them", path)
}

// startsLater reports whether a path below a working folder is of git, or of
// the settings of OnlyBash and Claude Code, in any spelling that a file system
// takes for the same.
func startsLater(rel string) bool {
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if goruntime.GOOS == "windows" {
			if strings.ContainsAny(part, ":~") { // a stream, or a short name
				return true
			}
			part = strings.TrimRight(part, ". ")
		}
		for _, name := range []string{".git", config.ProjectDir, ".claude", ".mcp.json"} {
			if strings.EqualFold(part, name) {
				return true
			}
		}
	}
	return false
}

// A restricted file is opened below its folder, so a link that is put in the
// way after the check leads nowhere else. Where commands are sandboxed too,
// the sandbox opens it, which follows no link at all.

func (cfg *Config) readRestricted(path string) ([]byte, error) {
	dir, rel, err := cfg.restrictedFile(path, false)
	if err != nil {
		return nil, err
	}
	if g, ok := cfg.Executor.(sandbox.FileGuard); ok {
		return g.ReadHostFile(filepath.Join(dir, rel))
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(rel)
}

func (cfg *Config) writeRestricted(path string, data []byte) error {
	dir, rel, err := cfg.restrictedFile(path, true)
	if err != nil {
		return err
	}
	if g, ok := cfg.Executor.(sandbox.FileGuard); ok {
		return g.WriteHostFile(filepath.Join(dir, rel), data)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.MkdirAll(filepath.Dir(rel), 0o755); err != nil {
		return errs.Errorf("create parent directories: %w", err)
	}
	return root.WriteFile(rel, data, 0o644)
}

const restrictedNames = 1000

// listRestricted are the names in a folder, for the read tool: a restricted
// run has no command that lists one.
func (cfg *Config) listRestricted(path string) ([]byte, error) {
	dir, rel, err := cfg.restrictedFile(path, false)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		at := filepath.Join(path, e.Name())
		if d, _ := cfg.Rules.decide("read", at, cfg.Workspace); d == ruleDeny || checkHostFile(cfg, at, false) != nil {
			continue
		}
		if e.IsDir() {
			names = append(names, e.Name()+"/")
		} else {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	if n := len(names) - restrictedNames; n > 0 {
		names = append(names[:restrictedNames], "… and "+strconv.Itoa(n)+" more")
	}
	return []byte(strings.Join(names, "\n") + "\n"), nil
}

// withoutBash is a file tool's description for a run that may have no bash.
func (cfg *Config) withoutBash(description string) string {
	if !cfg.Restricted {
		return description
	}
	return strings.NewReplacer("It reads files only: list a folder or search contents with bash (ls, rg, grep).", "For a folder it returns the names in it; those of folders end with /.",
		"read it (bash) before overwriting, and change only part of a file with bash instead", "read it before overwriting, and change only part of a file with edit").Replace(description)
}
