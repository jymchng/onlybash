package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// keepCut puts what a person saw of the turns that the last daemon did not live to
// end into their conversations: the prompt, what the model had said and the calls
// that lost their results. The conversation is written after an answer and after a
// batch of calls, the event log all the time. Whoever opens it again sees the same,
// and the model knows it. It is called once, before the server answers.
func (e *Executor) keepCut(ctx context.Context, cut []*core.Task) {
	for _, t := range cut {
		if err := e.keepCutTurn(ctx, t); err != nil {
			e.srv.Logger.Warn("keep what an interrupted turn had said", "task_id", t.ID, "err", err)
		}
	}
}

func (e *Executor) keepCutTurn(ctx context.Context, t *core.Task) error {
	if t.SessionID == "" {
		return nil // stored, and no further
	}
	s, err := e.srv.Store.GetSession(ctx, t.SessionID)
	if err != nil || s.Remote != nil {
		return err // a mirror's events are on the host that owns it
	}
	ws, err := e.workspace(s)
	if err != nil {
		return err
	}
	tr, err := e.srv.transcripts.Open(filepath.Join(ws, "memory", "transcript.json"))
	if err != nil {
		return err
	}
	events, err := e.srv.Store.ListEvents(ctx, t.ID, 0, 0)
	if err != nil {
		return errs.Errorf("list events of %s: %w", t.ID, err)
	}
	entries := tr.Entries()
	part := answerPart(ws, t.ID)
	whole, _ := os.ReadFile(part) // most answers are too short to need it
	defer os.Remove(part)
	said, compacted := cutAnswers(events, string(whole), entries)
	if !compacted && t.ParentTaskID == "" && !slices.ContainsFunc(entries, func(en runtime.TranscriptEntry) bool { return en.TaskID == t.ID }) && strings.TrimSpace(t.Input) != "" {
		tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: t.Input, Timestamp: t.CreatedAt, TaskID: t.ID})
	}
	for _, a := range said {
		tr.Append(runtime.TranscriptEntry{Role: model.RoleAssistant, Content: a.text, Timestamp: a.at})
	}
	if calls, _, err := e.interruptedCalls(ctx, s, ""); err != nil {
		return err
	} else if calls = slices.DeleteFunc(calls, func(c lostCall) bool { return c.taskID != t.ID }); len(calls) > 0 {
		tr.Append(runtime.NoticeEntry([]string{lostNotice(calls)}, []core.Notice{lostRow(calls)}))
	}
	tr.StopLast()
	return tr.Save()
}

// cutAnswer is what the model said in one request of a turn.
type cutAnswer struct {
	text string
	at   time.Time
}

// cutAnswers are the answers of a run that its transcript does not have, in order,
// and whether the run compacted its conversation. The transcript is written whole:
// what came before something that is in it is in it too, or was dropped on purpose.
// whole is the last answer, or "": the log keeps the end of a long one only.
func cutAnswers(events []*core.Event, whole string, entries []runtime.TranscriptEntry) (said []cutAnswer, compacted bool) {
	var begun time.Time
	open := false // the last of said is of the request that runs
	for _, ev := range events {
		if begun.IsZero() && ev.Type != "events.gap" {
			begun = ev.At
		}
		switch ev.Type {
		case "turn.start", "tool.start":
			open = false
		case "context.compacted":
			said, open, compacted = nil, false, true
		case "model.restart":
			if open {
				said, open = said[:len(said)-1], false
			}
		case "model.delta":
			text, _ := ev.Data["text"].(string)
			if !open {
				said, open = append(said, cutAnswer{at: ev.At}), true
			}
			said[len(said)-1].text += text
		}
	}
	if n := len(said); n > 0 && len(whole) > len(said[n-1].text) {
		said[n-1].text = whole
	}
	blank := func(a cutAnswer) bool { return strings.TrimSpace(a.text) == "" }
	said = slices.DeleteFunc(said, blank)
	for _, en := range entries {
		if en.Role != model.RoleAssistant || en.Timestamp.Before(begun) {
			continue
		}
		if i := slices.IndexFunc(said, func(a cutAnswer) bool {
			return strings.HasSuffix(strings.TrimSpace(en.Content), strings.TrimSpace(a.text))
		}); i >= 0 {
			said = said[i+1:]
		}
	}
	return said, compacted
}

// answerPart is the file with an answer that is still being written.
func answerPart(dir, task string) string { return filepath.Join(dir, "answer-"+task+".part") }

// partAfter is how many pieces of an answer the event log surely still has (it keeps
// 32 KiB of them): an answer with fewer needs no file.
const partAfter = 64

// answerParts keeps every long answer whole on the disk while it is written: the
// event log drops its beginning, the conversation has it at its end.
type answerParts struct {
	mu   sync.Mutex
	open map[string]*openAnswer // by task
}

type openAnswer struct {
	n    int
	text strings.Builder // until there is a file
	file *os.File
}

// see hears an event of a task whose conversation is in dir.
func (p *answerParts) see(ev *core.Event, dir func() (string, error)) {
	switch ev.Type {
	case "turn.start", "model.restart", "task.completed", "task.failed", "task.cancelled":
		p.mu.Lock()
		defer p.mu.Unlock()
		if a := p.open[ev.TaskID]; a != nil {
			delete(p.open, ev.TaskID)
			if a.file != nil {
				_ = a.file.Close()
				_ = os.Remove(a.file.Name())
			}
		}
	case "model.delta":
		text, _ := ev.Data["text"].(string)
		p.mu.Lock()
		defer p.mu.Unlock()
		a := p.open[ev.TaskID]
		if a == nil {
			if p.open == nil {
				p.open = map[string]*openAnswer{}
			}
			a = &openAnswer{}
			p.open[ev.TaskID] = a
		}
		a.n++
		if a.file != nil {
			_, _ = a.file.WriteString(text) // a full disk has its own notice
			return
		}
		a.text.WriteString(text)
		if a.n%partAfter != 0 {
			return
		}
		at, err := dir()
		if err != nil {
			return
		}
		if a.file, err = os.OpenFile(answerPart(at, ev.TaskID), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600); err != nil {
			a.file = nil
			return
		}
		_, _ = a.file.WriteString(a.text.String())
		a.text.Reset()
	}
}

// cutPart is the answer that a task was writing when its daemon died, or "" when it
// did something else. dir is the conversation's.
func cutPart(dir, task string, events []*core.Event) string {
	events = slices.DeleteFunc(slices.Clone(events), func(ev *core.Event) bool { return ev.TaskID != task })
	if len(events) == 0 || events[len(events)-1].Type != "model.delta" {
		return ""
	}
	whole, _ := os.ReadFile(answerPart(dir, task))
	said, _ := cutAnswers(events, string(whole), nil)
	if len(said) == 0 {
		return ""
	}
	return said[len(said)-1].text
}

// lostRow is what a person sees of a lostNotice.
func lostRow(calls []lostCall) core.Notice {
	what := "call"
	if len(calls) != 1 {
		what = "calls"
	}
	n := core.Notice{State: "stopped", Text: fmt.Sprintf("The daemon ended before the result of %d %s was kept", len(calls), what)}
	var parts []string
	for i := len(calls) - 1; i >= 0 && len(parts) < maxLostCalls; i-- { // the newest is the one that may still run
		c := calls[i]
		name := noticeText(c.command)
		if name == "" {
			name = noticeText(c.tool)
		}
		if c.finished {
			parts = append(parts, "finished: "+name)
		} else {
			parts = append(parts, "may not have finished: "+name)
		}
	}
	n.Detail = strings.Join(parts, " · ")
	return n
}
