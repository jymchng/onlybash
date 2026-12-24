package server

// Tool calls lost in a crash (PRD-062).
//
// The transcript is written after a whole batch of tool calls, so a daemon
// that is killed forgets calls that ran, while the event log has them. Before
// the first run of a conversation in this process, the executor compares the
// two and queues a notice for the model. The notice states facts only;
// nothing is run again.

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

const (
	// maxLostCalls bounds the calls one crashed run's notice lists.
	maxLostCalls = 10
	// maxLostText bounds a command or summary in the notice, in characters.
	maxLostText = 200
	// lostNoticeHead starts every notice, followed by the task id. The
	// notice in the transcript is the only record that the model was told.
	lostNoticeHead = "The daemon stopped without warning during an earlier run in this conversation\n(task "
)

// lostCall is a tool call that started in a crashed run and is missing from
// the transcript.
type lostCall struct {
	_        [0]func()
	taskID   string
	tool     string
	command  string
	summary  string
	finished bool // it has a tool.end; otherwise its outcome is unknown
	at       time.Time
}

// noteInterrupted queues a notice for each crashed run of the session whose
// calls the model does not know about. It looks once per session and process:
// a crash always means a new process.
func (e *Executor) noteInterrupted(ctx context.Context, s *core.Session, current string) {
	if s == nil || s.Remote != nil || e.srv.shells == nil {
		return // a mirror's events are on the host that owns it
	}
	e.mu.Lock()
	if e.checked == nil {
		e.checked = make(map[string]bool)
	}
	done := e.checked[s.ID]
	e.checked[s.ID] = true
	e.mu.Unlock()
	if done {
		return
	}
	calls, err := e.interruptedCalls(ctx, s, current)
	if err != nil {
		e.srv.Logger.Warn("look for interrupted tool calls", "session_id", s.ID, "err", err)
		return
	}
	for len(calls) > 0 {
		n := 1
		for n < len(calls) && calls[n].taskID == calls[0].taskID {
			n++
		}
		e.srv.shells.Notify(s.ID, lostNotice(calls[:n]))
		calls = calls[n:]
	}
}

// interruptedCalls lists the tool calls of this session's crashed runs that
// its transcript does not know about, oldest first. current is the task about
// to run: a resumed task may itself have crashed earlier.
func (e *Executor) interruptedCalls(ctx context.Context, s *core.Session, current string) ([]lostCall, error) {
	var (
		runs   [][]lostCall // newest first
		tr     *runtime.Transcript
		walked error
	)
	visit := func(taskID string, events []*core.Event) bool {
		if runEnded(events) {
			return false
		}
		if tr == nil {
			ws, err := e.workspace(s)
			if err != nil {
				walked = err
				return false
			}
			t, err := e.srv.transcripts.Open(filepath.Join(ws, "memory", "transcript.json"))
			if err != nil {
				walked = err
				return false
			}
			tr = t
		}
		entries := tr.Entries()
		calls, compacted := lostCalls(taskID, events, entries)
		if len(calls) > 0 && !lostNoticeGiven(entries, taskID) {
			runs = append(runs, calls)
		}
		// A run that compacted had started, so it was told about every
		// crash before it, and the summary took those notices away.
		return !compacted
	}
	if err := e.walkRuns(ctx, s.ID, current, visit); err != nil {
		return nil, err
	}
	if walked != nil {
		return nil, walked
	}
	var out []lostCall
	for i := len(runs) - 1; i >= 0; i-- {
		out = append(out, runs[i]...)
	}
	return out, nil
}

// walkRuns calls visit with the events of the session's tasks, newest first,
// until it returns false. Subagent tasks and tasks running in this process
// are left out.
func (e *Executor) walkRuns(ctx context.Context, sessionID, current string, visit func(string, []*core.Event) bool) error {
	st := e.srv.Store
	if ses, ok := st.(store.SessionEventStore); ok {
		events, ok, err := ses.SessionEvents(ctx, sessionID)
		if err != nil {
			return errs.Errorf("read session events: %w", err)
		}
		if ok {
			// The log is used alone: after a crash the task records may be
			// older than it, or missing.
			var order []string
			byTask := map[string][]*core.Event{}
			for _, ev := range events {
				if ev.TaskID == "" {
					continue
				}
				if byTask[ev.TaskID] == nil {
					order = append(order, ev.TaskID)
				}
				byTask[ev.TaskID] = append(byTask[ev.TaskID], ev)
			}
			for i := len(order) - 1; i >= 0; i-- {
				id := order[i]
				if id != current {
					if e.Tracked(id) {
						continue
					}
					if t, err := st.GetTask(ctx, id); err == nil && t.ParentTaskID != "" {
						continue
					}
				}
				if !visit(id, byTask[id]) {
					return nil
				}
			}
			return nil
		}
	}

	const pageSize = 20 // the newest task nearly always ends the walk
	f := store.TaskFilter{SessionID: sessionID, Roots: true, Descending: true, Limit: pageSize}
	for {
		tasks, err := st.ListTasks(ctx, f)
		if err != nil {
			return errs.Errorf("list session tasks: %w", err)
		}
		for _, t := range tasks {
			// A task that has not ended may be running in another server on
			// the same database, unless it is the one about to run here.
			if t.ID != current && (e.Tracked(t.ID) || !t.State.Terminal()) {
				continue
			}
			events, err := st.ListEvents(ctx, t.ID, 0, 0)
			if err != nil {
				return errs.Errorf("list events of %s: %w", t.ID, err)
			}
			if !visit(t.ID, events) {
				return nil
			}
		}
		if len(tasks) < pageSize {
			return nil
		}
		last := tasks[len(tasks)-1]
		f.Page = &store.Page{AfterCreatedAt: last.CreatedAt, AfterID: last.ID}
	}
}

// runEnded reports whether a run stopped by itself, so its transcript was
// saved. Terminal events written without the run's own doing do not count:
// a cancel request for a task nothing was running (no data), and a run that
// never began (an error before task.started, or a resume the state machine
// refused).
func runEnded(events []*core.Event) bool {
	started := false
	for _, ev := range events {
		switch ev.Type {
		case "task.started":
			started = true
		case "task.completed":
			return true
		case "task.cancelled":
			if len(ev.Data) > 0 {
				return true
			}
		case "task.failed":
			if cut, _ := ev.Data[core.EventInterrupted].(bool); cut {
				continue // written for a run that crashed, not by it
			}
			msg, _ := ev.Data["error"].(string)
			if started && !strings.Contains(msg, core.ErrInvalidTransition.Error()) {
				return true
			}
		}
	}
	return false
}

// lostCalls lists the calls a run started after the last one its transcript
// has, in order, and reports whether the run compacted its transcript (calls
// before that are in the summary).
func lostCalls(taskID string, events []*core.Event, entries []runtime.TranscriptEntry) (lost []lostCall, compacted bool) {
	// When each call id was last recorded. Some providers use an id again in
	// a later turn or run, so an id counts only when it was recorded after
	// its previous use began.
	recorded := map[string]time.Time{}
	for _, en := range entries {
		for _, c := range en.ToolCalls {
			at := en.Timestamp
			if at.IsZero() { // edited by hand: take it as known
				at = time.Unix(1<<40, 0)
			}
			if at.After(recorded[c.ID]) {
				recorded[c.ID] = at
			}
		}
	}
	var begun time.Time
	previous := map[string]time.Time{}
	open := map[string]int{} // call id -> index in lost
	for _, ev := range events {
		if begun.IsZero() && ev.Type != "events.gap" {
			begun = ev.At
		}
		id, _ := ev.Data["tool_call_id"].(string)
		switch ev.Type {
		case "context.compacted":
			lost, open, compacted = nil, map[string]int{}, true
		case "tool.start":
			at, known := recorded[id]
			if prev, again := previous[id]; again {
				known = known && at.After(prev)
			} else {
				known = known && !at.Before(begun)
			}
			previous[id] = ev.At
			if known {
				// The transcript is saved whole: what came before is in it,
				// or was dropped from it on purpose.
				lost, open = nil, map[string]int{}
				continue
			}
			c := lostCall{taskID: taskID, at: ev.At}
			c.tool, _ = ev.Data["tool"].(string)
			c.command, _ = ev.Data["command"].(string)
			open[id] = len(lost)
			lost = append(lost, c)
		case "tool.end":
			if i, ok := open[id]; ok {
				lost[i].finished = true
				lost[i].summary, _ = ev.Data["summary"].(string)
				delete(open, id)
			}
		}
	}
	return lost, compacted
}

// lostNoticeGiven reports whether the transcript has the notice about a task.
func lostNoticeGiven(entries []runtime.TranscriptEntry, taskID string) bool {
	head := lostNoticeHead + taskID + ","
	for _, en := range entries {
		if en.Role == "user" && strings.Contains(en.Content, head) {
			return true
		}
	}
	return false
}

// lostNotice is the text for one crashed run's calls.
func lostNotice(calls []lostCall) string {
	last := calls[len(calls)-1].at
	list := append([]lostCall(nil), calls...)
	sort.SliceStable(list, func(i, j int) bool { return !list[i].finished && list[j].finished })
	more := 0
	if len(list) > maxLostCalls {
		more = len(list) - maxLostCalls
		list = list[:maxLostCalls]
	}
	var b strings.Builder
	b.WriteString(lostNoticeHead + calls[0].taskID + ", " + last.UTC().Format("2006-01-02 15:04 UTC") + "). These tool calls had started and are\nmissing from the conversation above:")
	for _, c := range list {
		b.WriteString("\n- " + noticeText(c.tool))
		if cmd := noticeText(c.command); cmd != "" {
			b.WriteString(" `" + cmd + "`")
		}
		if !c.finished {
			b.WriteString(": outcome unknown. It may not have started, may have finished, or may still be running.")
			continue
		}
		b.WriteString(": finished, result lost.")
		if sum := noticeText(c.summary); sum != "" {
			b.WriteString(" Summary: " + sum)
		}
	}
	if more > 0 {
		fmt.Fprintf(&b, "\nand %d more", more)
	}
	return b.String()
}

var noticeTagRE = lazyregexp.New(`(?i)<(\s*/?\s*task-notification)`)

// noticeText makes text a model or a tool wrote safe inside a notice: one
// line, no control or invisible formatting characters, no notification tag,
// at most maxLostText characters.
func noticeText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	s = noticeTagRE.ReplaceAllString(s, "‹$1")
	if r := []rune(s); len(r) > maxLostText {
		s = string(r[:maxLostText-1]) + "…"
	}
	return s
}
