package runtime

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
)

// NoRoom is why an import that was read is not in the prompt.
const NoRoom = "no room left for instructions"

// loadInstructions reads the run's instruction files and what they import.
// An import is a read like any other: the rules for it and the sandbox hold.
func loadInstructions(ctx context.Context, cfg *Config) []memory.Loaded {
	return memory.Load(ctx, cfg.MemoryFiles, instructionImports(cfg))
}

func instructionImports(cfg *Config) memory.Imports {
	im := cfg.MemoryImports
	own := im.Refuse
	im.Refuse = func(path string) string {
		if own != nil {
			if why := own(path); why != "" {
				return why
			}
		}
		if checkHostFile(cfg, path, false) != nil {
			return "hidden by the sandbox"
		}
		return cfg.Rules.refusesRead(path, cfg.Workspace)
	}
	return im
}

// ProjectInstructions is what a run in dir would load, for /memory, /status
// and the question about imports. sources are the settings files whose rules
// count.
func ProjectInstructions(ctx context.Context, dir string, sources []string, index memory.Index) ([]memory.Loaded, error) {
	files, notes, err := config.ProjectMemory(dir)
	if len(files) == 0 {
		return nil, err
	}
	p, err := config.ReadTaskPermissions(dir, sources)
	if err != nil {
		return nil, err // a rule could be missing
	}
	cfg := &Config{
		MemoryFiles: files, MemoryImports: config.InstructionImports(dir), Workspace: dir,
		MemoryIndex: index, AutoMemory: notes, AutoCompactTokens: config.CompactAt(config.AutoCompactThreshold(), 0),
		Rules: &PermissionRules{Ask: p.Ask, Deny: p.Deny},
	}
	loaded := loadInstructions(ctx, cfg)
	placeInstructions(cfg, loaded, memoryPromptLimit(cfg, core.DefaultExecutionConfig(), ""), dir)
	return loaded, nil
}

// RulesAbove are the rules with paths of the folders above dir, and why one
// does not load with the files it is for: for /memory and the question about
// files from outside.
func RulesAbove(ctx context.Context, dir string, index memory.Index) []memory.Loaded {
	files := make([]memory.File, len(index.Above))
	for i := range files {
		files[i] = index.Above[i].File
		files[i].Scope = "Project"
	}
	return slices.DeleteFunc(memory.Load(ctx, files, config.InstructionImports(dir)), func(l memory.Loaded) bool { return !l.File.Above })
}

// placeInstructions is the prompt's part with the instruction files and the
// index, in at most limit bytes less the room for learned notes. What is left
// out or cut is marked in files.
func placeInstructions(cfg *Config, files []memory.Loaded, limit int, workspace string) string {
	index := cfg.MemoryIndex.Prompt(min(memory.MaxIndexBytes, limit/8), workspace)
	if cfg.AutoMemory != nil {
		limit -= min(limit/4, memory.MaxNotesBytes+512)
	}
	return memoryInstructions(files, limit-len(index)) + index
}

// RefusesRead reports whether a rule keeps the file path from being read
// without a question, in a conversation of the project root.
func (r *PermissionRules) RefusesRead(path, root string) bool {
	return r != nil && r.refusesRead(path, root) != ""
}

// refusesRead says why the rules keep path out of a prompt, or "". Nobody
// can be asked there, so an ask rule refuses too.
func (r *PermissionRules) refusesRead(path, root string) string {
	switch d, rule := r.readRule(path, root); d {
	case ruleDeny:
		return fmt.Sprintf("denied by the rule %q", rule)
	case ruleAsk:
		return fmt.Sprintf("the rule %q asks before it is read", rule)
	}
	return ""
}

// DeniesRead is the deny rule that keeps the file path from being read in a
// conversation of the project root, or "".
func (r *PermissionRules) DeniesRead(path, root string) string {
	if r == nil {
		return ""
	}
	if d, rule := r.readRule(path, root); d == ruleDeny {
		return rule
	}
	return ""
}

// IsOwnKeyFile reports whether path is one of the files with OnlyBash's own
// keys, under any name.
func IsOwnKeyFile(path string) bool {
	k := findOwnKeys()
	return k.is(path)
}

// readRule is the deny rule for reading path, else the ask rule.
func (r *PermissionRules) readRule(path, root string) (found ruleDecision, by string) {
	// path may have its links resolved where a rule's folder has not: a
	// project or home folder behind a link is tried under both names.
	paths := []string{path}
	if home, err := os.UserHomeDir(); err == nil {
		if real, err := filepath.EvalSymlinks(home); err == nil && real != home && memory.Within(real, path) {
			rel, _ := filepath.Rel(real, path)
			paths = append(paths, filepath.Join(home, rel))
		}
	}
	roots := []string{root}
	if real, err := filepath.EvalSymlinks(root); err == nil && real != root {
		roots = append(roots, real)
	}
	for _, p := range paths {
		for _, dir := range roots {
			switch d, rule := r.decide("read", p, dir); {
			case d == ruleDeny:
				return d, rule
			case d == ruleAsk:
				found, by = d, rule
			}
		}
	}
	return found, by
}

// memoryInstructions fits the most specific files first so they survive the
// size cap, each with its imports, then presents them in user-to-project
// order. Large files take what the others leave, so that one of them does not
// push out all the rest; the administrator's go before all. A file without room, or with room for its start, is
// marked in files.
func memoryInstructions(files []memory.Loaded, limit int) string {
	var managed, order, large []int
	for end := len(files); end > 0; {
		start := end - 1
		for start > 0 && files[start].From != "" {
			start--
		}
		for i := start; i < end; i++ {
			switch f := &files[i]; {
			case f.Why != "" || strings.TrimSpace(f.Text) == "":
			case f.File.Scope == memory.ScopeManaged:
				managed = append(managed, i)
			case f.Large():
				large = append(large, i)
			default:
				order = append(order, i)
			}
		}
		end = start
	}
	sections := make([]string, len(files))
	full := false
	for _, i := range slices.Concat(managed, order, large) {
		f := &files[i]
		by := ""
		if f.From != "" {
			by = fmt.Sprintf(", imported by %q", f.From)
		}
		header := fmt.Sprintf("\n### %s instructions (%q%s)\n\n", f.File.Scope, f.File.Path(), by)
		const marker = "\n[Memory file truncated]\n"
		room := limit - len(header) - len(marker) - 1
		if full = full || room <= 0; full {
			f.Why = NoRoom
			continue
		}
		if len(f.Text) > room {
			f.Text, f.Truncated = truncateBytes(f.Text, room), true
		}
		section := header + f.Text + "\n"
		if f.Truncated {
			section += marker
		}
		limit -= len(section)
		sections[i] = section
	}
	return strings.Join(sections, "")
}

// reportImports tells clients which files the instructions imported, which
// they named without effect, and which files were cut or left out.
func (e *EngineImpl) reportImports(cfg *Config, files []memory.Loaded) {
	var list []map[string]any
	for _, f := range files {
		if f.From == "" {
			continue
		}
		row := map[string]any{"path": f.File.Path(), "named": f.Named, "from": f.From}
		if f.Why != "" {
			row["not_loaded"] = f.Why
		} else {
			row["tokens"] = EstimateTokens(len(f.Text))
		}
		list = append(list, row)
	}
	if len(list) > 0 {
		e.emit(cfg, "instructions.imports", map[string]any{"files": list})
	}
	var cut []map[string]any
	for _, f := range files {
		if f.Why == NoRoom || f.Why != "" && f.From == "" || f.Why == "" && f.Truncated {
			row := map[string]any{"path": f.File.Path(), "bytes": f.Size}
			if f.Why != "" {
				row["not_loaded"] = f.Why
			} else {
				row["loaded_bytes"] = len(f.Text)
			}
			cut = append(cut, row)
		}
	}
	if len(cut) > 0 {
		e.emit(cfg, "instructions.cut", map[string]any{"files": cut})
	}
}
