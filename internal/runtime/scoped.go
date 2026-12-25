package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/filelist"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
)

const (
	scopedField = "project_instructions" // of a tool result
	scopedBytes = 40_000                 // added to one tool result
	scopedFiles = 50                     // named by one command that are looked at
	scopedWait  = 2 * time.Second
)

const scopedIntro = "Instructions for files that this call names. They count from now on, like those in the system prompt:\n"

// scoped is what a tool call adds to a conversation: the instructions for the
// files that it names.
type scoped struct {
	text  string
	files []string // recorded with the entry, so that none is there twice
	notes []string // for the person
}

// namedFiles are the files that a call names, with links resolved, each with
// its path as named when that is another one.
func namedFiles(ws *Workspace, call model.ToolCall) (out [][2]string) {
	var args struct{ Command, Path string }
	if json.Unmarshal([]byte(call.Arguments), &args) != nil {
		return nil
	}
	var paths []string
	switch call.Name {
	case "bash":
		for _, f := range filesOf(readCommands(args.Command), ws.Workspace) {
			paths = append(paths, f.paths[0])
		}
	case "view_image":
		if paths = []string{args.Path}; !filepath.IsAbs(args.Path) {
			paths[0] = filepath.Join(ws.Workspace, args.Path)
		}
	}
	for _, p := range paths {
		if len(out) == scopedFiles {
			break
		}
		if info, err := os.Stat(p); err != nil || !info.Mode().IsRegular() {
			continue
		}
		real, err1 := filepath.EvalSymlinks(p)
		dir, err2 := filepath.EvalSymlinks(filepath.Dir(p))
		if err1 != nil || err2 != nil {
			continue
		}
		f := [2]string{real, filepath.Join(dir, filepath.Base(p))}
		if f[0] == f[1] {
			f[1] = ""
		}
		if !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	return out
}

// inMain is a path in a run's own worktree as the one in the checkout whose
// instructions the run has.
func (cfg *Config) inMain(p string) string {
	a := cfg.Apart
	if a == nil || p == "" || memory.Within(realPath(a.Top), cfg.MemoryIndex.Dir) {
		return p
	}
	if rel, err := filepath.Rel(realPath(a.Top), p); err == nil && filepath.IsLocal(rel) {
		return filepath.Join(realPath(a.Main), rel)
	}
	return p
}

func realPath(p string) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// scopedInstructions loads the rules and instruction files for the files that
// a call names and that the conversation does not have. What it has is what
// its entries record: after a compaction they load again.
func (e *EngineImpl) scopedInstructions(ctx context.Context, cfg *Config, st *runState, call model.ToolCall, out toolResult) (add scoped) {
	if len(cfg.MemoryFiles) == 0 || cfg.MemoryIndex.Dir == "" || out.refused || ctx.Err() != nil {
		return add
	}
	ctx, cancel := context.WithTimeout(ctx, scopedWait)
	defer cancel()
	im := instructionImports(cfg)
	type cause struct {
		memory.Scoped
		trigger string
	}
	var files []memory.File
	causes := map[string]cause{}
	var has map[string]bool
	ignored := map[string]bool{}
	list := namedFiles(st.ws, call)
	if len(list) == 0 {
		return add
	}
	st.scopedMu.Lock()
	defer st.scopedMu.Unlock()
	for _, named := range list {
		for _, s := range cfg.MemoryIndex.For(ctx, cfg.inMain(named[0]), cfg.inMain(named[1])) {
			p := s.File.Path()
			if _, again := causes[p]; again {
				continue
			}
			if has == nil {
				has = st.instructionFiles()
			}
			if has[realPath(p)] || cfg.MemoryExcluded != nil && cfg.MemoryExcluded(p) || im.Refuse(p) != "" {
				continue
			}
			if s.Reason == memory.ReasonNested {
				skip, asked := ignored[s.File.Root]
				if !asked {
					skip = filelist.Ignored(ctx, cfg.MemoryIndex.Dir, s.File.Root)
					ignored[s.File.Root] = skip
				}
				if skip {
					continue
				}
			}
			causes[p] = cause{s, named[0]}
			files = append(files, s.File)
		}
	}
	if len(files) == 0 {
		return add
	}
	var b strings.Builder
	var left []string
	var reqs []hooks.Request
	room := scopedBytes
	why := cause{}
	for _, f := range memory.Load(ctx, files, im) {
		p := f.File.Path()
		if f.From == "" {
			why = causes[p]
		} else if has[realPath(p)] {
			continue
		}
		if f.Why != "" || strings.TrimSpace(f.Text) == "" {
			continue
		}
		by := ""
		if f.From != "" {
			by = fmt.Sprintf(", imported by %q", f.From)
		}
		section := fmt.Sprintf("\n### %s instructions (%q%s)\n\n%s\n", f.File.Scope, p, by, f.Text)
		const marker = "\n[Memory file truncated]\n"
		if cut := f.Truncated || len(section) > scopedBytes; cut && room == scopedBytes {
			section = truncateBytes(section, scopedBytes-len(marker)) + marker
		} else if len(section) > room {
			left = append(left, fmt.Sprintf("%q", p))
			continue
		}
		room -= len(section)
		b.WriteString(section)
		add.files = append(add.files, realPath(p))
		if st.reply.brought == nil {
			st.reply.brought = map[string]bool{}
		}
		st.reply.brought[realPath(p)] = true
		name := p
		if rel, err := filepath.Rel(cfg.MemoryIndex.Dir, p); err == nil && why.Reason != "" && f.File.Scope != "User" {
			name = filepath.ToSlash(rel)
		}
		add.notes = append(add.notes, "Loaded "+name)
		if cfg.Hooks != nil {
			req := e.hookRequest(cfg, hooks.InstructionsLoaded)
			req.Kind = why.Reason
			req.More = map[string]any{"file_path": p, "memory_type": memoryType(f.File), "trigger_file_path": why.trigger}
			if f.From != "" {
				req.Kind, req.More["parent_file_path"] = "include", f.From
			} else if len(why.Globs) > 0 {
				req.More["globs"] = why.Globs
			}
			if cfg.Hooks.Matches(req.Event, req.Kind, nil) {
				reqs = append(reqs, req)
			}
		}
	}
	if len(add.files) == 0 {
		return add
	}
	if len(left) > 0 {
		fmt.Fprintf(&b, "\n[No room in this result for %s: at most %d bytes are added to one. Read them with bash, or they load with the next call that names a file they are for.]\n", strings.Join(left, ", "), scopedBytes)
		add.notes = append(add.notes, fmt.Sprintf("%d more instruction %s had no room", len(left), pluralWord(len(left), "file", "files")))
	}
	add.text = scopedIntro + b.String()
	e.inBackground(ctx, cfg, reqs...)
	return add
}

// memoryType is what hooks call the scope of a file.
func memoryType(f memory.File) string {
	if strings.HasSuffix(f.Name, ".local.md") {
		return "Local"
	}
	return f.Scope
}

// instructionFiles are the instruction files that the conversation has, by
// their real paths. Text in it cannot say so: only what was recorded counts.
func (st *runState) instructionFiles() map[string]bool {
	has := map[string]bool{}
	for _, p := range st.startFiles {
		has[p] = true
	}
	for p := range st.reply.brought { // not recorded yet
		has[p] = true
	}
	for _, t := range st.tr.Entries() {
		for _, p := range t.Instructions {
			has[p] = true
		}
	}
	return has
}
