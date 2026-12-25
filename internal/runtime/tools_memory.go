package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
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

// placeInstructions is the prompt's part with the instruction files and the
// index, in at most limit bytes less the room for learned notes. What is left
// out or cut is marked in files.
func placeInstructions(cfg *Config, files []memory.Loaded, limit int, workspace string) string {
	index := cfg.MemoryIndex.Prompt(min(memory.MaxIndexBytes, limit/8), workspace)
	if cfg.AutoMemory != nil {
		limit -= min(limit/4, memory.MaxNotesBytes+256)
	}
	return memoryInstructions(files, limit-len(index)) + index
}

// refusesRead says why the rules keep path out of a prompt, or "". Nobody
// can be asked there, so an ask rule refuses too.
func (r *PermissionRules) refusesRead(path, root string) string {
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
	why := ""
	for _, p := range paths {
		for _, dir := range roots {
			switch d, rule := r.decide("read", p, dir); {
			case d == ruleDeny:
				return fmt.Sprintf("denied by the rule %q", rule)
			case d == ruleAsk:
				why = fmt.Sprintf("the rule %q asks before it is read", rule)
			}
		}
	}
	return why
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

func autoMemoryPrompt(notes *memory.Notes, limit int) string {
	if notes == nil || limit <= 0 {
		return ""
	}
	text, truncated, err := notes.Read()
	if err != nil || strings.TrimSpace(text) == "" && notes.Agent == "" {
		return ""
	}
	header := "\n## Learned project notes\n\nThese notes are context from previous sessions. Follow current user and project instructions if they conflict.\n\n"
	if notes.Agent != "" {
		header = "\n## Your notes\n\nThe tool auto_memory keeps notes that only the agent " + notes.Agent + " has, from one conversation to the next. Current user and project instructions go before them.\n\n"
		if strings.TrimSpace(text) == "" {
			text = "(empty so far)\n"
		}
	}
	const marker = "\n[Notes truncated. Use auto_memory to read them.]\n"
	room := limit - len(header) - len(marker)
	if room <= 0 {
		return ""
	}
	if len(text) > room {
		text = truncateBytes(text, room)
		truncated = true
	}
	if truncated {
		text += marker
	}
	return header + text
}

func (e *EngineImpl) autoMemoryTool(cfg *Config) tool {
	const name = "auto_memory"
	where := "in this project"
	if a := cfg.AutoMemory.Agent; a != "" {
		where = "of the agent " + a
	}
	return tool{
		schema: model.ToolSchema{
			Name:        name,
			Description: "Read or save learned notes for future sessions " + where + ". Useful for durable user preferences, verified project facts, or recurring pitfalls. Keep credentials, private data, and temporary task details out of these notes. Call with no arguments to read the current Markdown and version. Supply content and version to replace the document (including any notes you want to retain).",
			Parameters: objectSchema(map[string]any{
				"content": stringSchema(fmt.Sprintf("New Markdown for the notes, up to %d bytes. Omit to read.", memory.MaxNotesBytes)),
				"version": stringSchema("The version from the latest read. Required when saving."),
			}),
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args struct {
				Content *string `json:"content"`
				Version string  `json:"version"`
			}
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			if args.Content == nil {
				text, truncated, err := cfg.AutoMemory.Read()
				if err != nil {
					return errorResult("read auto memory: %v", err)
				}
				res := newResult()
				res.Data["content"] = text
				res.Data["version"] = memory.Version(text)
				res.Data["truncated"] = truncated
				return res
			}
			if args.Version == "" {
				return errorResult("version is required to save auto memory")
			}
			if permissionMode(cfg) == core.PermPlan {
				return errorResult("Plan mode is on: auto memory is read-only.")
			}
			if r := e.permit(ctx, cfg, permEdit, name, cfg.AutoMemory.File().Path(), false); r != nil {
				return *r
			}
			changed, err := cfg.AutoMemory.Save(ctx, args.Version, *args.Content)
			if err != nil {
				return errorResult("save auto memory: %v", err)
			}
			if changed {
				e.emit(cfg, "memory.updated", map[string]any{"action": "auto_memory_save"})
			}
			res := newResult()
			res.Data["version"] = memory.Version(*args.Content)
			return res
		},
	}
}
