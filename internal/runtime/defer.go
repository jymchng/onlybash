package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
)

// The stop_reason of a run that ends at a call which waits for an answer from
// outside, and of one whose waiting call has lost its tool.
const (
	stopDeferred    = "tool_deferred"
	stopUnavailable = "tool_deferred_unavailable"
)

// deferredCall is a call that a PreToolUse hook put off. `-p --resume`
// without a prompt makes it. Until then the transcript has a result that says
// so, since a call without one is not valid for providers.
type deferredCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

const putOffFile = "deferred.json"

// DeferredNote is what the transcript has as the result of a call that waits.
const DeferredNote = "This call has not been made yet: it waits for an answer from outside the conversation."

func keepDeferred(ws *Workspace, d *deferredCall) error {
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(ws.Memory, putOffFile), data, 0o600)
}

// takeDeferred is the call that waits in a conversation, or nil. It waits no
// more: a prompt drops it.
func takeDeferred(ws *Workspace) *deferredCall {
	path := filepath.Join(ws.Memory, putOffFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	_ = os.Remove(path)
	var d deferredCall
	if json.Unmarshal(data, &d) != nil || d.ID == "" || d.Name == "" {
		return nil
	}
	return &d
}

// deferCall puts off a call, as its hook wants. Only a print-mode run can: its
// caller reads the result and resumes. Nil sends the call through the normal
// checks.
func (e *EngineImpl) deferCall(cfg *Config, st *runState, hc hookedCall) *toolResult {
	if !taskFlag(cfg, "await_background_agents") || isSubagent(cfg) || cfg.Task.Metadata[core.MetaSchedule] != "" {
		e.hookDid(cfg, hooks.PreToolUse, hc.id, `"defer" works in the main conversation of onlybash -p only: this call is checked as usual`)
		return nil
	}
	r := errorResult(DeferredNote)
	if st.deferred != nil {
		r = errorResult("This call was not made, because %s, called before it, waits for an answer from outside. Make this call again.", st.deferred.Name)
	} else {
		st.deferred = &deferredCall{ID: hc.id, Name: hc.tool, Input: hc.input}
	}
	r.refused, r.deferred = true, true
	return &r
}

// endDeferred ends a run at the call that waits.
func (e *EngineImpl) endDeferred(ctx context.Context, st *runState) error {
	if err := st.tr.Save(); err != nil {
		return errs.Errorf("runtime: save transcript: %w", err)
	}
	if err := keepDeferred(st.ws, st.deferred); err != nil {
		err = errs.Errorf("runtime: keep the deferred call: %w", err)
		e.failRun(st, err, "failed")
		return err
	}
	st.stopReason = stopDeferred
	_ = e.checkpoint(ctx, st, "completed")
	e.transitionTask(st.cfg, core.TaskCompleted, "", "")
	e.reportEnded(st.cfg, st)
	e.emit(st.cfg, "task.completed", completionPayload(st, ""))
	return nil
}

// makeDeferred makes the call that waited: its hooks run again. Its result
// takes the place of the one that said it waits. text is what the run ends
// with when the call ends it.
func (e *EngineImpl) makeDeferred(ctx context.Context, cfg *Config, st *runState, d *deferredCall) (text string, ended bool, err error) {
	entries := st.tr.Entries()
	at := -1
	for i := range entries {
		if entries[i].Role == model.RoleTool && entries[i].ToolCallID == d.ID {
			at = i
		}
	}
	if at < 0 || !st.tools.has(d.Name) && !st.tools.waits(d.Name) {
		st.deferred, st.stopReason = d, stopUnavailable
		err := errs.Errorf("%s isn't available, so its deferred call didn't run. Make the tool available and resume again; a prompt drops the call", d.Name)
		if kerr := keepDeferred(st.ws, d); kerr != nil {
			err = errs.Errorf("%w (and it could not be kept: %w)", err, kerr)
		}
		e.failRun(st, err, "failed")
		return "", true, err
	}
	out, payload := e.runToolCall(ctx, cfg, st, model.ToolCall{ID: d.ID, Name: d.Name, Arguments: string(d.Input)})
	entries[at].Content, entries[at].Images, entries[at].Instructions = payload, out.images, out.instructions
	entries[at].Timestamp = e.now(cfg)
	if err := st.tr.Replace(entries); err != nil {
		return "", true, errs.Errorf("runtime: save transcript: %w", err)
	}
	if st.deferred != nil {
		return "", true, e.endDeferred(ctx, st)
	}
	if err := e.interruption(ctx, st); err != nil || !out.stop {
		return "", err != nil, err
	}
	text = out.hookStop
	if text == "" {
		text = fmt.Sprintf("Stopped: the call of %s was declined.", d.Name)
	}
	return text, true, nil
}

// waits reports whether a tool's definition is only fetched when it is used.
func (r *toolRegistry) waits(name string) bool {
	_, ok := r.deferred(name)
	return ok
}
