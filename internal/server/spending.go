package server

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/shell"
	"github.com/jymchng/onlybash/internal/store"
)

// spendingGather is how long replies gather before they are written: all runs
// of a project and model add to one row, so a write for each reply would make
// them wait for each other.
const spendingGather = 250 * time.Millisecond

// ledger holds what was spent until it is in the store. No run waits for the
// store. A crash loses what the last moment gathered.
type ledger struct {
	st store.SpendingStore

	writing sync.Mutex       // held by flush, so that a second one waits
	unsure  []unsureSpending // under writing

	mu   sync.Mutex
	rows []core.Spending // one for each day, project, model and conversation: a few
	// others is what each conversation cost besides its own turns' replies,
	// since its last turn ended.
	others map[string][]core.Spending
}

func newLedger(st store.SpendingStore) *ledger {
	return &ledger{st: st, others: map[string][]core.Spending{}}
}

func (l *ledger) add(s core.Spending) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.rows) == 0 {
		time.AfterFunc(spendingGather, l.flush)
	}
	l.rows = addSpending(l.rows, s)
}

// addSpending adds s to the row of its day, project, model, provider and
// conversation.
//
//go:noinline
func addSpending(rows []core.Spending, s core.Spending) []core.Spending {
	for i := range rows {
		if r := &rows[i]; r.Model == s.Model && r.Provider == s.Provider && r.Project == s.Project && r.Day == s.Day && r.Session == s.Session {
			r.Add(s)
			return rows
		}
	}
	return append(rows, s)
}

func sumSpending(rows []core.Spending) (sum core.Spending) {
	for _, s := range rows {
		sum.Add(s)
	}
	return sum
}

// flush writes what has gathered and waits for one that is under way.
func (l *ledger) flush() {
	l.writing.Lock()
	defer l.writing.Unlock()
	l.mu.Lock()
	rows := l.rows
	l.rows = nil
	l.mu.Unlock()
	for _, s := range rows {
		l.unsure = append(l.unsure, unsureSpending{core.NewID("spend_"), s})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for len(l.unsure) > 0 {
		s, err := l.unsure[0], error(nil)
		st, again := l.st.(store.SpendingOnceStore)
		if again {
			err = st.AddSpendingOnce(ctx, s.id, s.Spending)
		} else {
			err = l.st.AddSpending(ctx, s.Spending)
		}
		if err != nil {
			slog.Warn("record spending", "err", err, "again", again)
			if again { // the database is away for a moment (card #514)
				time.AfterFunc(spendingAgain, l.flush)
				return
			}
		}
		l.unsure = l.unsure[1:]
	}
	l.unsure = nil
}

// spendingAgain is how long after a failure the same is stored again.
const spendingAgain = 2 * time.Second

// unsureSpending is what may be in the store or not. With its id the store
// takes it once.
type unsureSpending struct {
	id string
	core.Spending
}

func (l *ledger) addOther(session string, s core.Spending) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.others[session] = addSpending(l.others[session], s)
}

// other is what others holds for session; take also forgets it.
func (l *ledger) other(session string, take bool) float64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	usd := sumSpending(l.others[session]).CostUSD
	if take {
		delete(l.others, session)
	}
	return usd
}

// runTally adds up one run's replies.
type runTally struct {
	mu   sync.Mutex
	rows []core.Spending
}

func (t *runTally) spent(others float64) *core.TaskSpending {
	t.mu.Lock()
	defer t.mu.Unlock()
	sum := sumSpending(t.rows)
	if sum.Tokens() == 0 && others == 0 {
		return nil
	}
	return &core.TaskSpending{SpendingGroup: sum.Group(""), OthersUSD: others}
}

// withModelUsage adds to the last event of a turn, for a client that asked
// with MetaDescribe, what each model used: the turn's own replies and what
// the conversation's others hold (subagents, goal checks).
func (s *Server) withModelUsage(task *core.Task, tally *runTally, limits func(model string) (window, output int), sink func(core.Event)) func(core.Event) {
	if task.Metadata[core.MetaDescribe] != "true" {
		return sink
	}
	return func(ev core.Event) {
		switch ev.Type {
		case "task.completed", "task.failed", "task.cancelled":
			tally.mu.Lock()
			rows := append([]core.Spending(nil), tally.rows...)
			tally.mu.Unlock()
			s.ledger.mu.Lock()
			rows = append(rows, s.ledger.others[task.SessionID]...)
			s.ledger.mu.Unlock()
			groups := make([]core.SpendingGroup, len(rows))
			for i, r := range rows {
				groups[i] = r.Group(r.Model)
				groups[i].ContextWindow, groups[i].MaxOutputTokens = limits(r.Model)
			}
			ev.Data["model_usage"] = groups
		}
		sink(ev)
	}
}

// spendingProject is the project under which spending in dir is counted.
func (s *Server) spendingProject(dir string) string {
	if s.ext != nil && s.ext.localProjects {
		return config.ProjectKey(dir)
	}
	return dir
}

// spentBy adds each reply of a run, or of a call made for its conversation,
// to what its project and the conversation session spent (PRD-078). Subagents are runs of their own, so
// they are counted there and nowhere else; a run that leaves nothing behind is
// not counted. provider is whose models answer. tally, when set, gets each reply too, and so does the
// conversation of, unless that is "".
func (s *Server) spentBy(task *core.Task, tally *runTally, provider, session, of string) func(modelID string, sentAt time.Time, u model.Usage, usd float64, priced bool) {
	counted := task == nil || task.Metadata[NoSpendingKey] != "true"
	project := ""
	if counted {
		project = s.spendingProject(settingsDir(task)) // a subagent's worktree has its parent's
	}
	return func(modelID string, sentAt time.Time, u model.Usage, usd float64, priced bool) {
		sp := core.Spending{
			Day: sentAt.Local().Format(time.DateOnly), Project: project, Model: modelID, Provider: provider, Session: session, CostUSD: usd,
			InputTokens: u.InputTokens, OutputTokens: u.OutputTokens, CacheReadTokens: u.CacheRead, CacheWriteTokens: u.CacheWrite,
			WebSearches: u.WebSearches,
		}
		if !priced {
			sp.UnpricedTokens = sp.Tokens()
		}
		if sp.Tokens() == 0 && usd == 0 {
			return
		}
		if tally != nil {
			tally.mu.Lock()
			tally.rows = addSpending(tally.rows, sp)
			tally.mu.Unlock()
		}
		if of != "" {
			s.ledger.addOther(of, sp)
		}
		if counted {
			s.ledger.add(sp)
		}
	}
}

// sessionBudget is the default budget for a turn of a conversation, nil when
// there is none or the turn or its agent has one of its own. Only then the
// earlier turns are looked up.
func (s *Server) sessionBudget(ctx context.Context, task *core.Task, agent *core.Agent, sessionID string, limit float64) (*runtime.SessionBudget, error) {
	if limit <= 0 || task.Execution.Unlimited || task.Execution.MaxBudgetUSD > 0 || agent.Execution.MaxBudgetUSD > 0 {
		return nil, nil
	}
	tasks, err := s.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true})
	if err != nil {
		return nil, err
	}
	return &runtime.SessionBudget{LimitUSD: limit, Told: func() bool { return s.warned(ctx, tasks, limit) },
		Earlier: func() float64 { return spentIn(tasks, task.ID) + s.ledger.other(sessionID, false) },
		Total: func() float64 {
			now, err := s.Store.ListTasks(context.WithoutCancel(ctx), store.TaskFilter{SessionID: sessionID, Roots: true})
			if err != nil {
				return 0
			}
			return spentIn(now, "") + s.ledger.other(sessionID, false)
		}}, nil
}

// warned reports whether one of the turns has warned that limit is near.
func (s *Server) warned(ctx context.Context, tasks []*core.Task, limit float64) bool {
	for _, t := range slices.Backward(tasks) {
		s.executor.flushEvents(t.ID)
		evs, err := s.Store.ListEvents(ctx, t.ID, 0, 0)
		if err != nil {
			slog.Warn("look for an earlier budget warning", "task_id", t.ID, "err", err)
			return false // twice rather than never
		}
		for _, ev := range evs {
			if ev.Type == "budget.warning" && ev.Data["max_cost"] == limit {
				return true
			}
		}
	}
	return false
}

// spentIn is what the turns cost, without the one named.
func spentIn(tasks []*core.Task, without string) (usd float64) {
	for _, t := range tasks {
		if t.ID == without || t.Spent == nil {
			continue
		}
		usd += t.Spent.OthersUSD
		if t.Spent.CostUSD != nil {
			usd += *t.Spent.CostUSD
		}
	}
	return usd
}

// budgetExceeded runs the person's budgetExceededCommand for a turn that a
// budget ended, with the turn as JSON on stdin. Only a server that stops waits
// for it.
func (s *Server) budgetExceeded(task *core.Task, agent *core.Agent) {
	st, err := config.LoadSettings() // without what a project's files say
	if err != nil || st.BudgetExceededCommand == "" {
		return
	}
	doc, err := json.Marshal(struct {
		*core.Task
		Provider string `json:"provider"`
		Model    string `json:"model"`
	}{task, agent.Provider, agent.Model})
	if err != nil {
		return
	}
	s.budgetCommands.start(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := shell.Command(ctx, shell.Path(), st.BudgetExceededCommand)
		cmd.Stdin, cmd.WaitDelay = bytes.NewReader(doc), time.Second
		if err := cmd.Run(); err != nil {
			slog.Warn("budgetExceededCommand", "err", err)
		}
	})
}

// commandRuns are the person's own commands that run beside the turns.
type commandRuns struct {
	mu   sync.Mutex
	ctx  context.Context // of all of them
	stop context.CancelFunc
	wg   sync.WaitGroup
	shut bool
}

func (c *commandRuns) start(run func(context.Context)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.shut {
		return
	}
	if c.ctx == nil {
		c.ctx, c.stop = context.WithCancel(context.Background())
	}
	c.wg.Go(func() { run(c.ctx) })
}

// commandPatience is how long a server that stops lets them finish.
const commandPatience = 5 * time.Second

func (c *commandRuns) close() {
	c.mu.Lock()
	c.shut = true
	stop := c.stop
	c.mu.Unlock()
	if stop == nil {
		return
	}
	late := time.AfterFunc(commandPatience, stop)
	c.wg.Wait()
	late.Stop()
	stop()
}

// latestTask is a session's newest task, or nil.
func (s *Server) latestTask(ctx context.Context, sessionID string) *core.Task {
	tasks, err := s.Store.ListTasks(ctx, store.TaskFilter{SessionID: sessionID, Roots: true, Descending: true, Limit: 1})
	if err != nil || len(tasks) == 0 {
		return nil
	}
	return tasks[0]
}
