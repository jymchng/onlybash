package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
)

// hostControl is what a program and a stream-json run say to each other beside
// the messages: the program interrupts a turn and, with --permission-prompts
// host, answers what would ask a person. The names are those of Claude Code's
// public documents; they do not show the lines themselves (docs/reference.md
// does).
type hostControl struct {
	_ [0]func()

	ctx   context.Context
	o     *Options
	queue *streamQueue

	mu      sync.Mutex
	session string // the conversation, "" until its first turn has begun
	running string // the turn's task, "" before the daemon has it
	stop    bool   // it is to be interrupted when it has begun
	calls   map[string]denial
	open    map[string]*hostQuestion
	gone    bool // no answer can come any more
}

// hostQuestion waits for the program's answer.
type hostQuestion struct {
	questions []core.Question
	call      denial
	limit     *time.Timer
}

// promptWait limits the wait for the program's answer.
const promptWait = "ONLYBASH_PERMISSION_PROMPT_TIMEOUT_MS"

func programWait() time.Duration {
	if d, ok := envvar.Millis(promptWait); ok && d >= 0 {
		return d
	}
	return 10 * time.Minute
}

func newHostControl(ctx context.Context, o *Options, q *streamQueue) *hostControl {
	return &hostControl{ctx: ctx, o: o, queue: q, session: o.SessionID, calls: map[string]denial{}, open: map[string]*hostQuestion{}}
}

func (h *hostControl) emit(line map[string]any) {
	h.mu.Lock()
	line["uuid"], line["session_id"] = lineUUID(), h.session
	h.mu.Unlock()
	if err := h.o.lineOut().write(h.ctx, line); err != nil {
		h.o.lineOut().stop(&lostOutput{err})
	}
}

func (h *hostControl) note(format string, args ...any) {
	fmt.Fprintf(errOut(h.o), "onlybash: stream-json input: "+format+"\n", args...)
}

// asks says whether the program answers questions.
func (h *hostControl) asks() bool { return h != nil && h.o.HostAnswers }

// began notes the task of the turn that the program may interrupt.
func (h *hostControl) began(task string) {
	h.mu.Lock()
	stop := h.stop
	h.running, h.stop = task, false
	h.mu.Unlock()
	if stop {
		h.interruptTask(task)
	}
}

// over notes that the turn has ended, and its questions with it.
func (h *hostControl) over() {
	h.mu.Lock()
	h.running, h.stop, h.session = "", false, h.o.SessionID
	clear(h.calls)
	for id := range h.open {
		h.dropLocked(id)
	}
	h.queue.over()
	h.mu.Unlock()
}

func (h *hostControl) dropLocked(id string) *hostQuestion {
	q := h.open[id]
	if q != nil && q.limit != nil {
		q.limit.Stop()
	}
	delete(h.open, id)
	return q
}

func (h *hostControl) interruptTask(task string) error {
	ctx, cancel := context.WithTimeout(h.ctx, stopWait)
	defer cancel()
	return stopTurns(ctx, h.o.Client, []string{task})
}

// see takes a turn's event, or that of a subagent which the call parent
// started.
func (h *hostControl) see(ev *core.Event, parent string) {
	if h == nil {
		return
	}
	if parent == "" && ev.SessionID != "" {
		h.mu.Lock()
		h.session = ev.SessionID
		h.mu.Unlock()
	}
	if !h.asks() {
		return
	}
	switch ev.Type {
	case "tool.start":
		call, _ := toolUse(ev)
		h.mu.Lock()
		h.calls[call.ID] = call
		h.mu.Unlock()
	case "question.asked":
		h.ask(ev, parent)
	case "question.answered":
		id, _ := ev.Data["approval_id"].(string)
		h.mu.Lock()
		h.dropLocked(id)
		h.mu.Unlock()
	}
}

// ask passes a question on to the program. Nothing is allowed by silence: when
// no answer can come or none does, the call is refused.
func (h *hostControl) ask(ev *core.Event, parent string) {
	id, _ := ev.Data["approval_id"].(string)
	raw, _ := json.Marshal(ev.Data["questions"])
	q := &hostQuestion{}
	if id == "" || json.Unmarshal(raw, &q.questions) != nil || len(q.questions) == 0 {
		return
	}
	first := &q.questions[0]
	if first.Kind == core.QuestionServer {
		h.refuse(id, q, "", false) // an MCP server asks for more than yes or no
		h.note("the MCP server %s asked for input, which a program cannot give; it was declined", first.From)
		return
	}
	wait := programWait()
	h.mu.Lock()
	q.call = h.calls[first.ToolUseID]
	gone := h.gone
	if !gone {
		h.open[id] = q
		if wait > 0 {
			q.limit = time.AfterFunc(wait, func() {
				h.close(id, fmt.Sprintf("The program that runs OnlyBash did not answer within %s, so this was refused.", wait))
			})
		}
	}
	h.mu.Unlock()
	if gone {
		h.refuse(id, q, inputGone, false)
		return
	}
	request := map[string]any{"subtype": "can_use_tool", "tool_name": q.call.Tool, "tool_use_id": first.ToolUseID, "input": q.call.Input,
		"title": first.Header, "description": strings.TrimSuffix(first.Question, "\n\nDo you want to proceed?")}
	line := map[string]any{"type": "control_request", "request_id": id, "request": request, "parent_tool_use_id": nil}
	if parent != "" {
		line["parent_tool_use_id"] = parent
	}
	h.emit(line)
}

const inputGone = "Nobody can answer: the program that runs OnlyBash has closed its input, so this was refused."

// inputEnded refuses what is open: no answer comes any more.
func (h *hostControl) inputEnded() {
	h.mu.Lock()
	h.gone = true
	var ids []string
	for id := range h.open {
		ids = append(ids, id)
	}
	h.mu.Unlock()
	for _, id := range ids {
		h.close(id, inputGone)
	}
}

// close refuses the question id if it is still open.
func (h *hostControl) close(id, why string) {
	h.mu.Lock()
	q := h.dropLocked(id)
	h.mu.Unlock()
	if q != nil {
		h.refuse(id, q, why, false)
	}
}

// option is the label of the choice with this scope, "" without one.
func (q *hostQuestion) option(scope string) string {
	for _, o := range q.questions[0].Options {
		if o.Scope == scope {
			return o.Label
		}
	}
	return ""
}

// refuse answers no. why reaches the model; without it, or with stop, the turn
// ends as when a person says no.
func (h *hostControl) refuse(id string, q *hostQuestion, why string, stop bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(h.ctx), stopWait)
	defer cancel()
	first, err := q.questions[0], error(nil)
	switch no := q.option(core.ScopeNo); {
	case why == "" || stop || no == "" && first.Kind != core.QuestionPlan:
		err = h.o.Client.DecideApproval(ctx, id, core.ApprovalDenied, "user")
	case first.Kind == core.QuestionPlan:
		err = h.o.Client.AnswerQuestions(ctx, id, map[string]string{first.Question: why}, "")
	default:
		err = h.o.Client.AnswerQuestions(ctx, id, map[string]string{first.Question: no}, why)
	}
	h.settled(ctx, id, err)
}

// settled ends the turn when its question could not be answered: it would wait
// for ever.
func (h *hostControl) settled(ctx context.Context, id string, err error) {
	if err == nil || client.IsConflict(err) || client.IsNotFound(err) {
		return // answered, or its turn has ended
	}
	h.note("the answer to %s was not taken: %v", id, err)
	if h.o.Client.DecideApproval(ctx, id, core.ApprovalDenied, "user") != nil {
		h.mu.Lock()
		task := h.running
		h.mu.Unlock()
		if task != "" {
			_ = h.interruptTask(task)
		}
	}
}

// controlLine is a line of the program that is no message.
type controlLine struct {
	RequestID string `json:"request_id"`
	Request   struct {
		Subtype string `json:"subtype"`
	} `json:"request"`
	Response struct {
		Subtype   string `json:"subtype"`
		RequestID string `json:"request_id"`
		Error     string `json:"error"`
		Response  struct {
			Behavior  string          `json:"behavior"`
			Message   string          `json:"message"`
			Interrupt bool            `json:"interrupt"`
			Input     json.RawMessage `json:"updatedInput"`
		} `json:"response"`
	} `json:"response"`
}

// request answers a control_request of the program.
func (h *hostControl) request(line []byte) {
	var c controlLine
	err := json.Unmarshal(line, &c)
	answer := map[string]any{"request_id": c.RequestID, "subtype": "success"}
	switch {
	case err != nil:
		err = errs.Errorf("the request cannot be read: %v", err)
	case c.Request.Subtype != "interrupt":
		err = errs.Errorf("%q is no request that OnlyBash knows; it knows interrupt", truncate(oneLine(c.Request.Subtype), 60))
	default:
		h.mu.Lock()
		busy, waiting := h.queue.waiting()
		task := h.running
		h.stop = busy && task == ""
		h.mu.Unlock()
		if task != "" {
			err = h.interruptTask(task)
		}
		answer["response"] = map[string]any{"still_queued": waiting}
	}
	if err != nil {
		answer["subtype"], answer["error"] = "error", err.Error()
		delete(answer, "response")
	}
	h.emit(map[string]any{"type": "control_response", "response": answer})
}

// response takes the program's answer to a question.
func (h *hostControl) response(line []byte) {
	var c controlLine
	bad := json.Unmarshal(line, &c)
	id, said := c.Response.RequestID, &c.Response.Response
	h.mu.Lock()
	q := h.dropLocked(id)
	h.mu.Unlock()
	switch {
	case q == nil:
		h.note("the control_response for %q answers no open question", truncate(oneLine(id), 60))
	case bad != nil:
		h.refuse(id, q, "The answer of the program that runs OnlyBash could not be read, so this was refused.", false)
	case c.Response.Subtype == "error":
		h.refuse(id, q, "The program that runs OnlyBash could not answer, so this was refused: "+c.Response.Error, false)
	case said.Behavior == "deny":
		h.refuse(id, q, firstNonEmptyStr(strings.TrimSpace(said.Message), "The program that runs OnlyBash refused this."), said.Interrupt)
	case said.Behavior != "allow":
		h.refuse(id, q, fmt.Sprintf("The program that runs OnlyBash answered %q, which is neither allow nor deny, so this was refused.", truncate(oneLine(said.Behavior), 60)), false)
	default:
		h.allow(id, q, said.Input)
	}
}

func (h *hostControl) allow(id string, q *hostQuestion, input json.RawMessage) {
	var changed any
	if len(input) > 0 {
		_ = json.Unmarshal(input, &changed)
	}
	answers, why := map[string]string{}, ""
	if q.questions[0].Kind == "" { // the model's own questions
		answers, why = hostAnswers(q.questions, input)
	} else if yes := q.option(core.ScopeOnce); yes == "" {
		why = "This can only be allowed in a terminal, so it was refused."
	} else if changed != nil && !reflect.DeepEqual(changed, q.call.Input) {
		why = "The program that runs OnlyBash allowed another input than the one it was asked about. OnlyBash runs a call as it is or not at all, so this was refused."
	} else {
		answers[q.questions[0].Question] = yes
	}
	if why != "" {
		h.refuse(id, q, why, false)
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(h.ctx), stopWait)
	defer cancel()
	h.settled(ctx, id, h.o.Client.AnswerQuestions(ctx, id, answers, ""))
}

// hostAnswers reads {"answers": {question: label or list of labels}}.
func hostAnswers(questions []core.Question, input json.RawMessage) (answers map[string]string, why string) {
	var given struct {
		Answers map[string]any `json:"answers"`
	}
	_ = json.Unmarshal(input, &given)
	answers = map[string]string{}
	for i := range questions {
		text := ""
		switch a := given.Answers[questions[i].Question].(type) {
		case string:
			text = a
		case []any:
			var labels []string
			for _, l := range a {
				if s, _ := l.(string); s != "" {
					labels = append(labels, s)
				}
			}
			text = strings.Join(labels, ", ")
		}
		if strings.TrimSpace(text) == "" {
			return nil, "no answer to: " + questions[i].Question
		}
		answers[questions[i].Question] = text
	}
	return answers, ""
}

// waiting is what an interrupt leaves in the queue: the messages' uuids. busy
// says whether one is being run.
func (q *streamQueue) waiting() (busy bool, ids []string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	ids = []string{}
	for _, m := range q.wait {
		if m.id != "" {
			ids = append(ids, m.id)
		}
	}
	return q.busy, slices.Clip(ids)
}

func (q *streamQueue) over() {
	q.mu.Lock()
	q.busy = false
	q.mu.Unlock()
}
