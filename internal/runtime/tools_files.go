package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/model"
)

// readArgs is the argument object for the read tool.
type readArgs struct {
	Path   string `json:"path"`
	Offset *int   `json:"offset,omitempty"`
	Limit  *int   `json:"limit,omitempty"`
}

// writeArgs is the argument object for the write tool.
type writeArgs struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// editArgs is the argument object for the edit tool.
type editArgs struct {
	Path       string `json:"path"`
	OldString  string `json:"old_string"`
	NewString  string `json:"new_string"`
	ReplaceAll bool   `json:"replace_all,omitempty"`
}

func (e *EngineImpl) readTool(cfg *Config, ws *Workspace) tool {
	return tool{
		schema: model.ToolSchema{
			Name:        "read",
			Description: readDescription,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":   stringSchema("The file to read, relative to the workspace root."),
					"offset": map[string]any{"type": "integer", "description": "The line to start at, counting from 1. Only for files too large to read whole."},
					"limit":  map[string]any{"type": "integer", "description": "How many lines to return. Only for files too large to read whole."},
				},
				"required": []string{"path"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args readArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			if args.Offset != nil && *args.Offset < 0 {
				return errorResult("offset must not be negative")
			}
			if args.Limit != nil && *args.Limit < 0 {
				return errorResult("limit must not be negative")
			}
			data, refused := e.openForRead(ctx, cfg, ws, "read", args.Path, 0)
			if refused != nil {
				return *refused
			}
			if imageKind(data) != "" && !utf8.Valid(data) {
				return imageResult(ws, args.Path, data)
			}
			if !utf8.Valid(data) {
				return errorResult("%q is not valid UTF-8 (%d bytes); use bash for binary content", args.Path, len(data))
			}
			text := strings.ReplaceAll(string(data), "\r\n", "\n")
			lines := strings.Split(text, "\n")
			// A trailing newline produces a final empty element; drop it so line
			// counts match what an editor shows.
			if n := len(lines); n > 0 && lines[n-1] == "" {
				lines = lines[:n-1]
			}
			total := len(lines)
			start := 0
			if args.Offset != nil && *args.Offset > 0 {
				start = *args.Offset - 1
			}
			end := total
			if args.Limit != nil && *args.Limit > 0 {
				end = start + *args.Limit
			}
			if start > total {
				start = total
			}
			if end > total {
				end = total
			}
			var b strings.Builder
			width := len(fmt.Sprintf("%d", total))
			for i := start; i < end; i++ {
				fmt.Fprintf(&b, "%*d\t%s\n", width, i+1, lines[i])
			}
			content, omitted := truncateOutput(b.String(), e.toolOutputBudget(cfg), "content")
			data2 := map[string]any{
				"path":          args.Path,
				"content":       content,
				"lines":         end - start,
				"total_lines":   total,
				"truncated":     omitted > 0,
				"bytes_omitted": omitted,
				"offset":        start + 1,
				"size_bytes":    len(data),
			}
			return toolResult{Data: data2}
		},
	}
}

// openForRead reads a file for read or view_image once its path, the sandbox and
// the permission rules allow it. limit bounds the size; 0 is no limit.
func (e *EngineImpl) openForRead(ctx context.Context, cfg *Config, ws *Workspace, tool, path string, limit int64) ([]byte, *toolResult) {
	fail := func(format string, args ...any) ([]byte, *toolResult) {
		r := errorResult(format, args...)
		return nil, &r
	}
	if path == "" {
		return fail("path is required")
	}
	abs, err := resolveWorkspacePath(ws, cfg, path)
	if err != nil {
		// Complete command output kept by the shell (PRD-046) is
		// readable, though it lives outside the workspace; write and
		// edit cannot reach it.
		if p, ok := insideReadOnlyRoot(toolOutputDir(ws), path); ok {
			abs, err = p, nil
		}
	}
	if err != nil && tool == viewImageName {
		if p, named, nerr := namedImage(cfg, path); named {
			abs, err = p, nerr
		} else if filepath.IsAbs(path) {
			err = fmt.Errorf("%w; an image outside it opens only if the user's own prompt of this turn names it by its full path", err)
		}
	}
	if err != nil {
		return fail("cannot read %q: %v", path, err)
	}
	if err := checkHostFile(cfg, abs, false); err != nil {
		return fail("cannot read %q: %v", path, err)
	}
	if r := e.permitRead(ctx, cfg, tool, abs); r != nil {
		return nil, r
	}
	// A link must not lead around a rule for the file it names.
	if target := linkTarget(cfg.Workspace, abs); target != abs {
		if d, rule := cfg.Rules.decide(tool, target, cfg.Workspace); d == ruleDeny {
			_, r := fail("Reading %s has been denied by the rule %q in %s.", path, rule, cfg.Rules.source(rule))
			r.refused = true
			return nil, r
		}
	}
	info, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fail("file %q does not exist", path)
		}
		return fail("cannot stat %q: %v", path, err)
	}
	if info.IsDir() {
		return fail("%q is a directory; list it with bash", path)
	}
	if !info.Mode().IsRegular() {
		return fail("%q is not a regular file", path)
	}
	if limit > 0 && info.Size() > limit {
		return fail("%q has %d bytes and the limit is %d; if it is an image, make a smaller copy with bash and open that", path, info.Size(), limit)
	}
	data, err := readHostFile(cfg, abs)
	if err != nil {
		return fail("cannot read %q: %v", path, err)
	}
	return data, nil
}

// linkTarget is abs with its symbolic links followed, written under root as
// the rules are when it is inside; abs when it has none.
func linkTarget(root, abs string) string {
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return abs
	}
	if r, err := filepath.EvalSymlinks(root); err == nil && within(r, real) {
		if rel, err := filepath.Rel(r, real); err == nil {
			return filepath.Join(root, rel)
		}
	}
	return real
}

func (e *EngineImpl) writeTool(cfg *Config, ws *Workspace) tool {
	return tool{
		schema: model.ToolSchema{
			Name:        "write",
			Description: writeDescription,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":    stringSchema("The file to write, relative to the workspace root; missing parent folders are created."),
					"content": stringSchema("The complete content of the file."),
				},
				"required": []string{"path", "content"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args writeArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			if args.Path == "" {
				return errorResult("path is required")
			}
			abs, err := resolveWorkspacePath(ws, cfg, args.Path)
			if err != nil {
				return errorResult("cannot write %q: %v", args.Path, err)
			}
			if err := checkHostFile(cfg, abs, true); err != nil {
				return errorResult("cannot write %q: %v", args.Path, err)
			}
			if r := e.permit(ctx, cfg, permEdit, "write", args.Path, false); r != nil {
				return *r
			}
			if err := writeHostFile(cfg, abs, []byte(args.Content)); err != nil {
				return errorResult("cannot write %q: %v", args.Path, err)
			}
			return toolResult{Data: map[string]any{
				"path":  args.Path,
				"bytes": len(args.Content),
				"lines": countLines(args.Content),
			}}
		},
	}
}

func (e *EngineImpl) editTool(cfg *Config, ws *Workspace) tool {
	return tool{
		schema: model.ToolSchema{
			Name:        "edit",
			Description: editDescription,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":        stringSchema("The file to change, relative to the workspace root."),
					"old_string":  stringSchema("The exact text to replace, indentation included; it must occur once unless replace_all is set."),
					"new_string":  stringSchema("The text to put in its place; it must differ from old_string."),
					"replace_all": map[string]any{"type": "boolean", "description": "Replace every occurrence of old_string (default false), e.g. to rename a variable."},
				},
				"required": []string{"path", "old_string", "new_string"},
			},
		},
		exec: func(ctx context.Context, raw json.RawMessage) toolResult {
			var args editArgs
			if err := decodeArgs(raw, &args); err != nil {
				return errorResult("%v", err)
			}
			if args.Path == "" {
				return errorResult("path is required")
			}
			if args.OldString == "" {
				return errorResult("old_string must not be empty")
			}
			if args.OldString == args.NewString {
				return errorResult("old_string and new_string are identical")
			}
			abs, err := resolveWorkspacePath(ws, cfg, args.Path)
			if err != nil {
				return errorResult("cannot edit %q: %v", args.Path, err)
			}
			if err := checkHostFile(cfg, abs, true); err != nil {
				return errorResult("cannot edit %q: %v", args.Path, err)
			}
			if r := e.permit(ctx, cfg, permEdit, "edit", args.Path, false); r != nil {
				return *r
			}
			data, err := readHostFile(cfg, abs)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return errorResult("file %q does not exist", args.Path)
				}
				return errorResult("cannot read %q: %v", args.Path, err)
			}
			text := string(data)
			count := strings.Count(text, args.OldString)
			if count == 0 {
				return errorResult("old_string was not found in %q", args.Path)
			}
			if count > 1 && !args.ReplaceAll {
				return errorResult("old_string occurs %d times in %q; add more context or set replace_all", count, args.Path)
			}
			replaced := count
			if args.ReplaceAll {
				text = strings.ReplaceAll(text, args.OldString, args.NewString)
			} else {
				text = strings.Replace(text, args.OldString, args.NewString, 1)
				replaced = 1
			}
			if err := writeHostFile(cfg, abs, []byte(text)); err != nil {
				return errorResult("cannot write %q: %v", args.Path, err)
			}
			return toolResult{Data: map[string]any{
				"path":     args.Path,
				"replaced": replaced,
				"bytes":    len(text),
			}}
		},
	}
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

// insideReadOnlyRoot resolves an absolute path inside root (no symlink
// escapes), for folders the read tool may open but nothing may write.
func insideReadOnlyRoot(root, path string) (string, bool) {
	if root == "" || !filepath.IsAbs(path) {
		return "", false
	}
	r, err := filepath.Rel(root, path)
	if err != nil || r == ".." || strings.HasPrefix(r, "../") || r == "." {
		return "", false
	}
	p, err := resolveInside(root, r)
	return p, err == nil
}
