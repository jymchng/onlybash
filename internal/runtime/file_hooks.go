package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// Hooks on Edit and Write, such as a formatter for each changed file or a
// guard for .env. The model has no such tools here: it changes files with
// bash. So those hooks hear of the files that a command changes, one after the
// other, as if they had been edited.

// hookedFiles is for how many files of one command such hooks run.
const hookedFiles = 50

// fileHooks reports whether hooks on Edit or Write, and not on Bash, wait for
// the event.
func fileHooks(cfg *Config, event string) bool {
	h, ok := cfg.Hooks.(interface{ ForFiles(event string) bool })
	return ok && h.ForFiles(event)
}

// fileRequest is what a hook is told of one file: that it was written when it
// is new, edited when it was there.
func (e *EngineImpl) fileRequest(cfg *Config, event, id, path string, created bool) hooks.Request {
	tool := "edit"
	if created {
		tool = "write"
	}
	input, _ := json.Marshal(map[string]string{"path": path})
	req := e.toolHook(cfg, event, tool, id, input)
	req.ByCommand = true
	return req
}

// beforeFiles asks the PreToolUse hooks on Edit and Write about the files that
// a command names as those it writes. They can refuse the command or have the
// person asked; a yes to one file is no yes to the command. What a script
// changes is not known before it ran.
func (e *EngineImpl) beforeFiles(ctx context.Context, cfg *Config, st *runState, call *model.ToolCall, input json.RawMessage) (d hooks.Decision, refused *toolResult, notes []string) {
	var args struct{ Command string }
	_ = json.Unmarshal(input, &args)
	var paths []string
	for _, w := range commandWrites(args.Command, cfg.Workspace, written) {
		// Of a link, the file behind it too; after "cd a || cd b", both.
		for _, p := range w.paths {
			if !slices.Contains(paths, p) {
				paths = append(paths, p)
			}
		}
	}
	if len(paths) > hookedFiles { // the hook would not hear of the rest
		r := errorResult("The command names more than %d files, and a PreToolUse hook on Edit or Write has to be asked about each. Change them in several commands.", hookedFiles)
		r.refused = true
		return hooks.None, &r, nil
	}
	d = hooks.None
	for _, p := range paths {
		_, err := os.Stat(p)
		out := e.runHooks(ctx, cfg, e.fileRequest(cfg, hooks.PreToolUse, call.ID, p, err != nil))
		notes = append(notes, hookNotes(st.ws, hooks.PreToolUse, out.Context)...)
		switch out.Decision {
		case hooks.Block:
			r := errorResult("A PreToolUse hook refused this call for the file %s. Its reason: %s", p, hookText(st.ws, out.Reason))
			r.why("hook", "reason", out.Reason, "path", p)
			r.refused = true
			if out.Stop {
				r.stop, r.hookStop = true, "Stopped by a PreToolUse hook: "+truncateRunes(out.Reason, hookTextMax)
			}
			return d, &r, notes
		case hooks.Ask:
			d = hooks.Ask
		}
	}
	return d, nil, notes
}

// afterFiles runs the PostToolUse hooks on Edit and Write for the files that a
// command changed, and returns what they say to the model.
func (e *EngineImpl) afterFiles(ctx context.Context, cfg *Config, st *runState, call *model.ToolCall, out *toolResult) (notes []string) {
	c := out.changes
	if c == nil || out.refused || !fileHooks(cfg, hooks.PostToolUse) {
		return nil
	}
	n := 0
	for _, p := range c.Paths {
		if slices.Contains(c.Deleted, p) || ctx.Err() != nil {
			continue // a removed file is no edit
		}
		if n++; n > hookedFiles {
			continue
		}
		created := slices.Contains(c.Created, p)
		req := e.fileRequest(cfg, hooks.PostToolUse, call.ID, p, created)
		req.Response = editResponse(c, p, created)
		res := e.runHooks(ctx, cfg, req)
		texts := res.Context
		if res.Decision == hooks.Block {
			texts = append([]string{res.Reason}, texts...)
		}
		for i, t := range texts {
			if strings.TrimSpace(t) != "" {
				texts[i] = filepath.Base(p) + ": " + t
			}
		}
		notes = append(notes, hookNotes(st.ws, hooks.PostToolUse, texts)...)
		if res.Stop {
			out.stop, out.hookStop = true, "Stopped by a PostToolUse hook: "+truncateRunes(res.StopReason, hookTextMax)
			return notes
		}
	}
	if n > hookedFiles {
		e.hookDid(cfg, hooks.PostToolUse, call.ID, "ran for "+strconv.Itoa(hookedFiles)+" of the "+strconv.Itoa(n)+" files that the command changed")
	}
	return notes
}

// editResponse is the result of an edit, in the fields that Claude Code
// documents.
func editResponse(c *snapshot.Changes, path string, created bool) map[string]any {
	r := map[string]any{"filePath": path, "type": "update"}
	if created {
		r["type"] = "create"
	}
	for i := range c.Files {
		if c.Files[i].Path == path {
			r["structuredPatch"] = hunks(c.Files[i].Lines)
		}
	}
	return r
}
