package tui

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// forwardEnd bounds the wait for the last events of subagents that ended.
const forwardEnd = 3 * time.Second

// forwarder prints what subagents do: messages like the conversation's own,
// whose parent_tool_use_id names the call that started the subagent. As in
// Claude Code these are the task and the tool calls of the agent's own
// subagents, and with --forward-subagent-text also what they say, at every
// depth.
type forwarder struct {
	_ [0]func()

	ctx  context.Context
	stop context.CancelFunc
	c    *client.Client
	host *hostControl // their questions go to it
	emit func(line map[string]any)
	text bool // --forward-subagent-text
	mu   sync.Mutex
	seen map[string]bool
	wg   sync.WaitGroup
	// denied are the refused calls; told, whether each gets a line.
	denied []denial
	told   bool
}

func newForwarder(ctx context.Context, o *Options, emit func(map[string]any)) *forwarder {
	ctx, stop := context.WithCancel(ctx)
	return &forwarder{ctx: ctx, stop: stop, c: o.Client, host: o.lineOut().host, emit: emit, text: o.ForwardSubagents, told: o.PermissionPromptTool == "", seen: map[string]bool{}}
}

// see follows the subagent that ev starts, if it starts one; quiet, only for
// its questions and what it was refused.
func (f *forwarder) see(ev *core.Event, quiet bool) {
	if f == nil || ev.Type != "subagent.started" {
		return
	}
	str := func(k string) string { s, _ := ev.Data[k].(string); return s }
	id, agent, call, model := str("child_task_id"), str("agent_id"), str("tool_call_id"), str("model")
	f.mu.Lock()
	defer f.mu.Unlock()
	if id == "" || f.seen[id] {
		return
	}
	f.seen[id] = true
	f.wg.Add(1)
	go func() {
		defer f.wg.Done()
		f.follow(id, agent, call, model, quiet)
	}()
}

func (f *forwarder) follow(id, agent, call, model string, quiet bool) {
	var session string
	line := func(role string, block map[string]any) {
		if quiet {
			return
		}
		m := messageLine(session, role, model, block)
		if call != "" {
			m["parent_tool_use_id"] = call
		}
		f.emit(m)
	}
	if t, err := f.c.GetTask(f.ctx, id); err == nil {
		session = t.SessionID
		line("user", map[string]any{"type": "text", "text": t.Input})
	}
	var text strings.Builder
	calls := map[string]denial{}
	turn := 0.0
	flush := func() {
		if text.Len() > 0 && f.text {
			line("assistant", map[string]any{"type": "text", "text": text.String()})
		}
		text.Reset()
	}
	var seq int64
	for done := false; !done && f.ctx.Err() == nil; {
		err := f.c.FollowEvents(f.ctx, id, seq, func(ev *core.Event) {
			if ev.Seq > 0 && ev.Seq <= seq {
				return
			}
			seq = max(seq, ev.Seq)
			f.host.see(ev, call)
			f.see(ev, !f.text)
			switch ev.Type {
			case "model.delta":
				if t, _ := ev.Data["turn"].(float64); t > turn {
					flush()
					turn = t
				}
				s, _ := ev.Data["text"].(string)
				text.WriteString(s)
			case "model.restart":
				text.Reset()
			case "tool.start":
				flush()
				use, block := toolUse(ev)
				calls[use.ID] = use
				line("assistant", block)
			case "tool.end":
				id, _ := ev.Data["tool_call_id"].(string)
				if why, refused := ev.Data["refused"].(string); refused && calls[id].ID != "" {
					f.refuse(calls[id], why, session, agent, ev.Data["refused_by_hook"] == true)
				}
				delete(calls, id)
				line("user", toolResult(ev))
			case "task.completed", "task.failed", "task.cancelled":
				if out, _ := ev.Data["output"].(string); text.Len() == 0 && turn == 0 {
					text.WriteString(out) // the answer came without deltas
				}
				flush()
				done = true
			}
		})
		if client.IsNotFound(err) {
			return
		}
	}
}

// refuse keeps a refused call for the result and reports it, as printJSON does
// for the conversation's own.
func (f *forwarder) refuse(c denial, why, session, agent string, byHook bool) {
	f.mu.Lock()
	f.denied = append(f.denied, c)
	f.mu.Unlock()
	if byHook || !f.told {
		return
	}
	line := deniedLine(c, why)
	line["type"], line["session_id"] = "system", session
	if agent != "" {
		line["agent_id"] = agent
	}
	f.emit(line)
}

// refused are the calls that subagents were refused.
func (f *forwarder) refused() []denial {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.denied
}

func deniedLine(c denial, why string) map[string]any {
	return map[string]any{"subtype": "permission_denied", "tool_name": c.Tool, "tool_use_id": c.ID, "message": why}
}

// close waits for the subagents that ended to be printed to the end.
func (f *forwarder) close() {
	if f == nil {
		return
	}
	timer := time.AfterFunc(forwardEnd, f.stop)
	f.wg.Wait()
	timer.Stop()
	f.stop()
}

// toolUse is the call that ev starts and its block.
func toolUse(ev *core.Event) (denial, map[string]any) {
	id, _ := ev.Data["tool_call_id"].(string)
	name, _ := ev.Data["tool"].(string)
	var input any = map[string]any{}
	if raw, _ := ev.Data["arguments"].(string); raw != "" {
		_ = json.Unmarshal([]byte(raw), &input)
	}
	return denial{name, id, input}, map[string]any{"type": "tool_use", "id": id, "name": name, "input": input}
}

// toolResult is the block of a call that ended.
func toolResult(ev *core.Event) map[string]any {
	isErr, _ := ev.Data["is_error"].(bool)
	content, _ := ev.Data["summary"].(string)
	if p, _ := ev.Data["output"].(string); p != "" {
		content = p
	}
	if why, _ := ev.Data["refused"].(string); why != "" {
		content = why // as the model reads it
	}
	return map[string]any{"type": "tool_result", "tool_use_id": ev.Data["tool_call_id"], "content": content, "is_error": isErr}
}

// hookLine is a hook's start or end, nil when nobody asked for it: the daemon
// gives only those an id. Without a start of its own ("async", "invalid") a
// hook has none.
func hookLine(ev *core.Event) map[string]any {
	str := func(k string) string { s, _ := ev.Data[k].(string); return s }
	if str("hook_id") == "" {
		return nil
	}
	line := map[string]any{"subtype": "hook_started", "hook_id": str("hook_id"), "hook_name": str("hook_name"), "hook_event": str("event")}
	if ev.Type == "hook.started" {
		return line
	}
	line["subtype"], line["stdout"], line["stderr"] = "hook_response", str("stdout"), str("stderr")
	line["output"], line["outcome"] = str("stdout")+str("stderr"), "error"
	code, ran := ev.Data["exit_code"]
	if ran {
		line["exit_code"] = code
	}
	switch n, _ := code.(float64); {
	case str("outcome") == "cancelled":
		line["outcome"] = "cancelled"
	case ran && n == 0:
		line["outcome"] = "success"
	}
	return line
}
