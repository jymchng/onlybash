package runtime

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/workflow/saved"
	"github.com/jymchng/onlybash/internal/workflow/script"
)

// ScriptInfo is the public state of a workflow script's run (PRD-081), which
// is kept with the background shells: both go on after their turn, are
// listed, read and stopped.
type ScriptInfo struct {
	_      [0]func()
	Name   string         `json:"name"`
	File   string         `json:"file,omitempty"`
	Phases []script.Phase `json:"phases,omitempty"`
	Agents []ScriptAgent  `json:"agents,omitempty"`
	// Tokens and CostUSD are what its agents used so far.
	Tokens  int64   `json:"tokens,omitempty"`
	CostUSD float64 `json:"cost_usd,omitempty"`
	// Result is what the script returned, Error why it failed; for one run
	// only, as an agent's Prompt and Result.
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ScriptAgent is one agent() call.
type ScriptAgent struct {
	_         [0]func()
	ID        int        `json:"id"`
	Label     string     `json:"label"`
	Phase     string     `json:"phase,omitempty"`
	State     string     `json:"state"` // queued, or a shell's state
	TaskID    string     `json:"task_id,omitempty"`
	Tokens    int64      `json:"tokens,omitempty"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	Prompt    string     `json:"prompt,omitempty"`
	Result    string     `json:"result,omitempty"`
}

const (
	agentQueued = "queued"
	// scriptText is how much of an agent's prompt and answer a run keeps for
	// who looks at it.
	scriptText = 16 << 10
)

// scriptRun is a run of a workflow. It stands where a command's executor does.
type scriptRun struct {
	sandbox.Executor // none: only Exec is called

	workflow saved.Workflow
	args     json.RawMessage
	delegate func(ctx context.Context, ref, prompt string) (string, error)
	over     func(usd float64, tokens int64) error // the budget is used up
	from     context.Context                       // for its values
	callID   string
	ended    func(*scriptRun, error)

	mu    sync.Mutex
	info  ScriptInfo
	agent map[int]int // where in info.Agents
	why   error       // it was stopped for this
	stop  context.CancelFunc
}

// snapshot is a copy of the state; whole adds the texts.
func (s *scriptRun) snapshot(whole bool) *ScriptInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.info
	out.Agents = slices.Clone(s.info.Agents)
	out.Phases = slices.Clone(s.info.Phases)
	if !whole {
		out.Result = ""
		for i := range out.Agents {
			out.Agents[i].Prompt, out.Agents[i].Result = "", ""
		}
	}
	return &out
}

// end stops the run because of why.
func (s *scriptRun) end(why error) {
	s.mu.Lock()
	if s.why == nil {
		s.why = why
	}
	stop := s.stop
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// Exec implements sandbox.Executor: it runs the script to its end.
func (s *scriptRun) Exec(ctx context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	ctx, cancel := context.WithTimeout(ctx, req.Timeout)
	defer cancel()
	s.mu.Lock()
	s.stop = cancel
	if s.why != nil {
		cancel()
	}
	s.mu.Unlock()
	out := &lineWriter{w: req.Output}
	defer s.watchBudget(ctx)()
	r := script.Runner{AtOnce: agentsAtOnce(), Agent: func(ctx context.Context, c script.Call) (json.RawMessage, error) { return s.call(ctx, out, c) },
		Queued: s.queued, Note: func(kind, text string) {
			if kind == script.KindPhase {
				s.phase(text)
				text = "== " + text
			}
			out.line(text)
		}}
	value, err := r.Run(ctx, s.workflow.Source, s.args)
	s.mu.Lock()
	if s.why != nil {
		err = s.why
	}
	s.info.Result = resultText(value)
	code := 0
	if err != nil {
		s.info.Result, s.info.Error, code = "", err.Error(), 1
		out.line("Failed: " + err.Error())
	} else {
		out.line("Result:\n" + s.info.Result)
	}
	s.closeAgents()
	s.mu.Unlock()
	s.ended(s, err)
	return &sandbox.ExecResult{ExitCode: code}, nil
}

// resultText is a JSON value as a person reads it: a text without quotes.
func resultText(v json.RawMessage) string {
	var text string
	if json.Unmarshal(v, &text) == nil && string(v) != "null" {
		return text
	}
	return string(v)
}

// agentsAtOnce is how many agents of a run work at the same time: Claude
// Code's CLAUDE_CODE_WORKFLOW_MAX_CONCURRENT_AGENTS, else 16, fewer on a small
// machine.
func agentsAtOnce() int {
	if n, ok := envvar.Int("ONLYBASH_WORKFLOW_MAX_CONCURRENT_AGENTS"); ok && n > 0 {
		return min(n, 256)
	}
	return min(16, 4*goruntime.NumCPU())
}

// closeAgents marks what still ran as stopped. s.mu is held.
func (s *scriptRun) closeAgents() {
	now := time.Now().UTC()
	for i := range s.info.Agents {
		if a := &s.info.Agents[i]; a.EndedAt == nil {
			a.State, a.EndedAt = ShellKilled, &now
		}
	}
}

func (s *scriptRun) phase(title string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(s.info.Phases, func(p script.Phase) bool { return p.Title == title }) {
		s.info.Phases = append(s.info.Phases, script.Phase{Title: title})
	}
}

// queued notes an agent() call, before it has its turn.
func (s *scriptRun) queued(c script.Call) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.agent == nil {
		s.agent = map[int]int{}
	}
	s.agent[c.ID] = len(s.info.Agents)
	s.info.Agents = append(s.info.Agents, ScriptAgent{ID: c.ID, Label: agentLabel(c), Phase: c.Phase, State: agentQueued, Prompt: truncateRunes(c.Prompt, scriptText)})
}

func (s *scriptRun) change(id int, f func(*ScriptAgent)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.info.Agents[s.agent[id]])
}

// agentLabel is the call's label, else the beginning of its prompt.
func agentLabel(c script.Call) string {
	return truncateRunes(strings.Join(strings.Fields(cmp.Or(c.Label, c.Prompt)), " "), 60)
}

// call has one agent do its work. null stands for an agent that was stopped
// or whose model did not answer.
func (s *scriptRun) call(ctx context.Context, out *lineWriter, c script.Call) (json.RawMessage, error) {
	name := agentLabel(c)
	now := time.Now().UTC()
	s.change(c.ID, func(a *ScriptAgent) { a.State, a.StartedAt = ShellRunning, &now })
	out.line(fmt.Sprintf("agent %d started: %s", c.ID, name))
	began := false
	opts := DelegationOptions{
		Description: name, Background: true, ToolCallID: s.callID, Isolation: cmp.Or(c.Isolation, "none"),
		Model: c.Model, Schema: string(c.Schema), Script: s.workflow.Name,
		Started: func(t *core.Task) {
			began = true
			s.change(c.ID, func(a *ScriptAgent) { a.TaskID = t.ID })
		},
	}
	var answer string
	err := agentOptionProblem(c)
	if err == nil {
		dctx := withScript(WithDelegationOptions(valuesOf{ctx, s.from}, opts), scriptScope{ctx, func(usd float64, tokens int64) {
			s.spent(c.ID, usd, tokens)
		}})
		answer, err = s.delegate(dctx, cmp.Or(c.AgentType, "workflow "+s.workflow.Name), c.Prompt)
		if err == nil && len(c.Schema) > 0 {
			err = fitsSchema(c.Schema, answer)
		}
	}
	ended := time.Now().UTC()
	stopped := errors.Is(err, context.Canceled) || errors.Is(err, ErrCancelled)
	s.change(c.ID, func(a *ScriptAgent) {
		a.EndedAt, a.State, a.Result = &ended, ShellCompleted, truncateRunes(answer, scriptText)
		if err != nil {
			a.State, a.Result = ShellFailed, truncateRunes(err.Error(), scriptText)
		}
		if stopped {
			a.State, a.Result = ShellKilled, ""
		}
	})
	switch {
	case stopped:
		out.line(fmt.Sprintf("agent %d was stopped: %s", c.ID, name))
		return nil, nil
	case err != nil:
		out.line(fmt.Sprintf("agent %d failed: %s: %v", c.ID, name, err))
		if began && !errors.Is(err, errNoSchema) {
			return nil, nil
		}
		return nil, err
	}
	out.line(fmt.Sprintf("agent %d finished: %s", c.ID, name))
	if len(c.Schema) > 0 {
		return json.RawMessage(answer), nil
	}
	return json.Marshal(answer)
}

// errNoSchema: an agent answered, but not in the form that was asked for.
var errNoSchema = errors.New("the answer does not have the form of the schema")

func fitsSchema(schema json.RawMessage, answer string) error {
	var want map[string]any
	var v any
	_ = json.Unmarshal(schema, &want)
	err := json.Unmarshal([]byte(answer), &v)
	if err == nil {
		err = checkSchema(want, v, "$")
	}
	if err != nil {
		return errs.Errorf("%w: %w", errNoSchema, err)
	}
	return nil
}

func agentOptionProblem(c script.Call) error {
	if c.Isolation != "" && c.Isolation != "worktree" && c.Isolation != "none" {
		return errs.Errorf("agent(): isolation must be \"worktree\" or \"none\"")
	}
	if len(c.Schema) > 0 {
		var schema map[string]any
		if json.Unmarshal(c.Schema, &schema) != nil || schema["type"] != "object" {
			return errs.Errorf("agent(): schema must be a JSON Schema of type \"object\"")
		}
	}
	return nil
}

// spent counts what an agent, or one that it started, used.
func (s *scriptRun) spent(id int, usd float64, tokens int64) {
	s.mu.Lock()
	s.info.CostUSD += usd
	s.info.Tokens += tokens
	s.info.Agents[s.agent[id]].Tokens += tokens
	s.mu.Unlock()
	if err := s.over(usd, tokens); err != nil {
		s.end(err)
	}
}

// watchBudget ends the run at a limit that nobody's spending brings: the time.
func (s *scriptRun) watchBudget(ctx context.Context) (stop func()) {
	tick := time.NewTicker(time.Second)
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if err := s.over(0, 0); err != nil {
					s.end(err)
				}
			}
		}
	}()
	return tick.Stop
}

// lineWriter writes whole lines, from several goroutines.
type lineWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lineWriter) line(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	_, _ = io.WriteString(l.w, s+"\n")
}

// valuesOf is a context with the end of one and the values of another.
type valuesOf struct {
	context.Context
	values context.Context
}

func (v valuesOf) Value(key any) any {
	if x := v.Context.Value(key); x != nil { // context's own bookkeeping
		return x
	}
	return v.values.Value(key)
}

// scriptScope is what the agents of a workflow script belong to, at any
// depth: they end with it, and what they spend counts there.
type scriptScope struct {
	run   context.Context
	spent func(usd float64, tokens int64)
}

type scriptScopeKey struct{}

func withScript(ctx context.Context, s scriptScope) context.Context {
	return context.WithValue(ctx, scriptScopeKey{}, s)
}

func scriptOf(ctx context.Context) scriptScope {
	s, _ := ctx.Value(scriptScopeKey{}).(scriptScope)
	return s
}

// SpentInScript tells the workflow script that a run belongs to, if any, what
// a reply cost.
func SpentInScript(ctx context.Context) func(usd float64, tokens int64) { return scriptOf(ctx).spent }

// LeaveScripts ends the workflows of a conversation that nobody has open any
// more and returns what the model and the person are to hear of it: no turn
// starts for it.
func (r *Shells) LeaveScripts(sessionID string) (texts []string, rows []core.Notice) {
	r.mu.Lock()
	var runs []*shell
	for _, sh := range r.shells {
		if sh.script != nil && sh.info.SessionID == sessionID && sh.info.State == ShellRunning {
			runs = append(runs, sh)
		}
	}
	r.mu.Unlock()
	var out notices
	for _, sh := range runs {
		sh.script.end(LeftError{})
		<-sh.done
		if sh.script.left() { // it may have ended by itself just before
			out.add(scriptNotice(sh.script, LeftError{}, sh.info.EndedAt.Sub(sh.info.StartedAt)))
		}
	}
	return out.texts, out.rows
}

// NoticeEntry is a transcript entry with notices, for a conversation without a
// turn.
func NoticeEntry(texts []string, rows []core.Notice) TranscriptEntry {
	return notices{texts, rows}.entry(time.Now().UTC())
}

func (s *scriptRun) left() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return errors.As(s.why, new(LeftError)) && s.info.Error != ""
}

// RunningScripts are the sessions in which a workflow runs.
func (r *Shells) RunningScripts() (sessions []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, sh := range r.shells {
		if sh.script != nil && sh.info.State == ShellRunning && !slices.Contains(sessions, sh.info.SessionID) {
			sessions = append(sessions, sh.info.SessionID)
		}
	}
	return sessions
}
