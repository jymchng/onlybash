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
	_ [0]func()
	// RunID names it for resumeFromRunId, and Script is the file with what it
	// ran, if there is one.
	RunID  string         `json:"run_id,omitempty"`
	Script string         `json:"script,omitempty"`
	Name   string         `json:"name"`
	File   string         `json:"file,omitempty"`
	Phases []script.Phase `json:"phases,omitempty"`
	Agents []ScriptAgent  `json:"agents,omitempty"`
	// Tokens and CostUSD are what its agents used so far.
	Tokens  int64   `json:"tokens,omitempty"`
	CostUSD float64 `json:"cost_usd,omitempty"`
	// Large: it has unusually many agents or will take many tokens. The client
	// says so, as Claude Code does; nothing is stopped.
	Large bool `json:"large,omitempty"`
	// Result is what the script returned, Error why it failed; for one run
	// only, as an agent's Prompt and Result.
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
	// Paused: the person ended it to go on later. ResumedAs is the shell of the
	// run that went on from it, and Resumable whether one can.
	Paused    bool   `json:"paused,omitempty"`
	Resumable bool   `json:"resumable,omitempty"`
	ResumedAs string `json:"resumed_as,omitempty"`
	// SaveTo are the files in which the person can keep the script, for one
	// run only.
	SaveTo *SavePlaces `json:"save_to,omitempty"`
}

// SavePlaces are a project's file, "" without a project, and the person's own.
type SavePlaces struct {
	Project string `json:"project,omitempty"`
	User    string `json:"user,omitempty"`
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
	// ElapsedMS is as a shell's.
	ElapsedMS int64  `json:"elapsed_ms,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
	Result    string `json:"result,omitempty"`
	// Saved: its answer is from the run before. Tries is how often it began,
	// when that is more than once.
	Saved bool `json:"saved,omitempty"`
	Tries int  `json:"tries,omitempty"`

	began, ended time.Time // as a shell's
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
	many     int // agents that make it large; 0 with ultracode, which wants large runs
	args     json.RawMessage
	delegate func(ctx context.Context, ref, prompt string) (string, error)
	over     func(usd float64, tokens int64) error // the budget is used up
	room     *BudgetMeter
	from     context.Context // for its values
	callID   string
	ended    func(*scriptRun, error)
	again    func() (shellID string) // starts a run that goes on from this one
	before   []script.Answer         // of the run that this one goes on from
	kept     keptAnswers
	save     SavePlaces

	mu    sync.Mutex
	info  ScriptInfo
	agent map[int]int // where in info.Agents
	tries map[int]context.CancelCauseFunc
	why   error // it was stopped for this
	stop  context.CancelFunc
}

// snapshot is a copy of the state; whole adds the texts.
func (s *scriptRun) snapshot(whole bool) *ScriptInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.info
	out.Agents = slices.Clone(s.info.Agents)
	for i := range out.Agents {
		a := &out.Agents[i]
		a.ElapsedMS = ranFor(a.began, a.ended).Milliseconds()
	}
	out.Phases = slices.Clone(s.info.Phases)
	out.Resumable = s.again != nil && out.ResumedAs == "" && out.Error != ""
	out.Large = s.large()
	if whole {
		out.SaveTo = &s.save
	} else {
		out.Result = ""
		for i := range out.Agents {
			out.Agents[i].Prompt, out.Agents[i].Result = "", ""
		}
	}
	return &out
}

const (
	manyAgents = 25
	manyTokens = 1_500_000
)

// large: more agents than s.many are planned, or the tokens of those that
// ended let expect more than manyTokens for all.
func (s *scriptRun) large() bool {
	ended := 0
	for _, a := range s.info.Agents {
		if a.EndedAt != nil {
			ended++
		}
	}
	all := len(s.info.Agents)
	return s.many > 0 && (all > s.many || s.info.Tokens > manyTokens || ended > 0 && s.info.Tokens/int64(ended)*int64(all) > manyTokens)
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
		Queued: s.queued, Saved: s.before, Answered: s.kept.add, Reused: s.reused, Note: func(kind, text string) {
			if kind == script.KindPhase {
				s.phase(text)
				text = "== " + text
			}
			out.line(text)
		}}
	value, err := r.Run(ctx, s.workflow.Source, s.args)
	for _, a := range s.unused() {
		s.kept.add(a)
	}
	s.kept.close()
	s.mu.Lock()
	if s.why != nil {
		err = s.why
		s.info.Paused = errors.As(err, new(PausedError))
	}
	s.info.Result = resultText(value)
	code := 0
	if err != nil {
		s.info.Result, s.info.Error, code = "", err.Error(), 1
		if errors.Is(err, context.Canceled) {
			s.info.Error = "it was stopped; p in /workflows resumes it"
		}
		out.line("Failed: " + s.info.Error)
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
	ended := time.Now()
	now := ended.UTC()
	for i := range s.info.Agents {
		if a := &s.info.Agents[i]; a.EndedAt == nil {
			a.State, a.EndedAt, a.ended = ShellKilled, &now, ended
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
	if c.Phase == "" && len(s.workflow.Phases) > 0 {
		c.Phase = s.workflow.Phases[0].Title // models list the phases and forget to begin the first
	}
	s.agent[c.ID] = len(s.info.Agents)
	s.info.Agents = append(s.info.Agents, ScriptAgent{ID: c.ID, Label: agentLabel(c), Phase: c.Phase, State: agentQueued, Prompt: truncateRunes(c.Prompt, scriptText)})
}

// unused are the answers of the run before that this one was ended too early to
// use: the next run may.
func (s *scriptRun) unused() (out []script.Answer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	got, differs := map[int]bool{}, script.MaxAgents+1
	for _, a := range s.kept.all() {
		got[a.ID] = true
	}
	for _, a := range s.before {
		if i, called := s.agent[a.ID]; called && !s.info.Agents[i].Saved {
			differs = min(differs, a.ID)
		}
	}
	for _, a := range s.before {
		if !got[a.ID] && a.ID < differs {
			out = append(out, a)
		}
	}
	return out
}

// reused notes an agent() call whose answer is from the run before.
func (s *scriptRun) reused(c script.Call, value json.RawMessage) {
	s.change(c.ID, func(a *ScriptAgent) {
		now := time.Now().UTC()
		a.State, a.StartedAt, a.EndedAt, a.Saved = ShellCompleted, &now, &now, true
		a.Result = truncateRunes(resultText(value), scriptText)
	})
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
	start := time.Now()
	now := start.UTC()
	s.change(c.ID, func(a *ScriptAgent) { a.State, a.StartedAt, a.began = ShellRunning, &now, start })
	out.line(fmt.Sprintf("agent %d started: %s", c.ID, name))
	began := false
	opts := DelegationOptions{
		Description: name, Background: true, ToolCallID: s.callID, Isolation: cmp.Or(c.Isolation, "none"),
		Model: c.Model, Schema: string(c.Schema), MaxTurns: c.MaxTurns, Script: s.workflow.Name,
		Started: func(t *core.Task) {
			began = true
			s.change(c.ID, func(a *ScriptAgent) { a.TaskID = t.ID })
		},
	}
	var answer string
	err := agentOptionProblem(c)
	if err == nil {
		answer, err = s.try(ctx, c, opts)
		if err == nil && len(c.Schema) > 0 {
			err = fitsSchema(c.Schema, answer)
		}
	}
	end := time.Now()
	ended := end.UTC()
	stopped := errors.Is(err, context.Canceled) || errors.Is(err, ErrCancelled)
	s.change(c.ID, func(a *ScriptAgent) {
		a.ended = end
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
		if began && !errors.Is(err, errNoSchema) && !errors.Is(err, errNoStructured) {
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

// try has the agent work on its prompt, and from the start again each time the
// person asks for that.
func (s *scriptRun) try(ctx context.Context, c script.Call, opts DelegationOptions) (answer string, err error) {
	for n := 1; ; n++ {
		actx, cancel := context.WithCancelCause(ctx)
		s.mu.Lock()
		if s.tries == nil {
			s.tries = map[int]context.CancelCauseFunc{}
		}
		delete(s.tries, c.ID)
		if n < maxTries {
			s.tries[c.ID] = cancel
		}
		s.mu.Unlock()
		dctx := withScript(WithDelegationOptions(valuesOf{actx, s.from}, opts), scriptScope{run: actx, spent: func(usd float64, tokens int64) {
			s.spent(c.ID, usd, tokens)
		}, room: s.room})
		answer, err = s.delegate(dctx, cmp.Or(c.AgentType, "workflow "+s.workflow.Name), c.Prompt)
		again := ctx.Err() == nil && errors.Is(context.Cause(actx), errAgain)
		s.mu.Lock()
		delete(s.tries, c.ID)
		s.mu.Unlock()
		cancel(nil)
		if err == nil || !again {
			return answer, err
		}
		s.change(c.ID, func(a *ScriptAgent) { a.Tries, a.TaskID = n+1, "" })
	}
}

// restart has a running agent begin again and reports whether it does.
func (s *scriptRun) restart(id int) bool {
	s.mu.Lock()
	cancel := s.tries[id]
	s.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel(errAgain)
	return true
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
	room  *BudgetMeter // of the run that started the workflow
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
			out.add(scriptNotice(sh.script, LeftError{}, sh.ran()))
		}
	}
	return out.texts, out.rows
}

// NoticeEntry is a transcript entry with notices, for a conversation without a
// turn.
func NoticeEntry(texts []string, rows []core.Notice) TranscriptEntry {
	return notices{texts: texts, rows: rows}.entry(time.Now().UTC())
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

// PauseScript ends a workflow's run so that it can go on later.
func (r *Shells) PauseScript(id string) (ShellInfo, error) {
	r.mu.Lock()
	sh, ok := r.shells[id]
	r.mu.Unlock()
	if !ok || sh.script == nil {
		return ShellInfo{}, ErrNoRun
	}
	sh.script.end(PausedError{})
	info, _ := r.Kill(id)
	return info, nil
}

// ErrNoRun: there is no such run of a workflow.
var ErrNoRun = errors.New("there is no such run of a workflow")

// ResumeScript starts a run that goes on from the ended run id: the agents
// that finished in it are not asked again.
func (r *Shells) ResumeScript(id string) (ShellInfo, error) {
	r.mu.Lock()
	sh, ok := r.shells[id]
	r.mu.Unlock()
	if !ok || sh.script == nil {
		return ShellInfo{}, ErrNoRun
	}
	select {
	case <-sh.done:
	default:
		return ShellInfo{}, errs.Errorf("it still runs")
	}
	s := sh.script
	s.mu.Lock()
	again := s.again
	if s.info.Error == "" || s.info.ResumedAs != "" {
		again = nil
	}
	s.again = nil // once
	s.mu.Unlock()
	if again == nil {
		return ShellInfo{}, errs.Errorf("it cannot go on: it finished, or another run went on from it")
	}
	next := again()
	s.mu.Lock()
	s.info.ResumedAs = next
	s.mu.Unlock()
	info, _ := r.Get(next)
	return info, nil
}

// RestartScriptAgent has a running agent of a run begin its work again.
func (r *Shells) RestartScriptAgent(id string, agent int) error {
	r.mu.Lock()
	sh, ok := r.shells[id]
	r.mu.Unlock()
	switch {
	case !ok || sh.script == nil:
		return ErrNoRun
	case !sh.script.restart(agent):
		return errs.Errorf("that agent does not run, or began %d times already", maxTries)
	}
	return nil
}

// SaveScript keeps the script of a run as a file that /NAME starts, and
// returns its path.
func (r *Shells) SaveScript(id string, project, overwrite bool) (string, error) {
	r.mu.Lock()
	sh, ok := r.shells[id]
	r.mu.Unlock()
	if !ok || sh.script == nil {
		return "", ErrNoRun
	}
	path := sh.script.save.User
	if project {
		path = sh.script.save.Project
	}
	return path, saved.Save(path, sh.script.workflow.Source, project, overwrite)
}

// runs reports whether the run of a conversation goes on.
func (r *Shells) runs(sessionID, runID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, sh := range r.shells {
		if sh.script != nil && sh.info.SessionID == sessionID && sh.info.State == ShellRunning && sh.script.info.RunID == runID {
			return true
		}
	}
	return false
}
