package goalflow

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/errs"
)

// GoalStatus is a goal's lifecycle (PRD-020).
type GoalStatus string

const (
	GoalPending   GoalStatus = "pending"
	GoalActive    GoalStatus = "active"
	GoalPostponed GoalStatus = "postponed"
	GoalVerified  GoalStatus = "verified" // terminal
	GoalSkipped   GoalStatus = "skipped"  // terminal
	GoalDeleted   GoalStatus = "deleted"  // terminal, logical
)

// Terminal reports whether the goal is resolved.
func (s GoalStatus) Terminal() bool {
	return s == GoalVerified || s == GoalSkipped || s == GoalDeleted
}

func (s GoalStatus) valid() bool {
	switch s {
	case GoalPending, GoalActive, GoalPostponed, GoalVerified, GoalSkipped, GoalDeleted:
		return true
	}
	return false
}

// ControlRequest is a phase control asked for on the active goal, applied
// at the next safe boundary (PRD-021).
type ControlRequest struct {
	_         [0]func()
	Operation string    `json:"operation"`
	Reason    string    `json:"reason"`
	Source    string    `json:"source"`
	At        time.Time `json:"at"`
}

// Goal is one entry of the list. Its id is never reused.
type Goal struct {
	ID                    string          `json:"goal_id"`
	Text                  string          `json:"text"`
	Status                GoalStatus      `json:"status"`
	Attempts              int             `json:"attempts"`
	ImplementationSummary string          `json:"implementation_summary,omitempty"`
	VerificationEvidence  string          `json:"verification_evidence,omitempty"`
	Files                 []string        `json:"files,omitempty"`
	CreatedRevision       int64           `json:"created_revision"`
	CreatedBy             string          `json:"created_by"`
	Reason                string          `json:"reason,omitempty"` // why skipped, deleted or postponed
	ControlRequest        *ControlRequest `json:"control_request,omitempty"`
	Check                 *Check          `json:"check,omitempty"`
	CheckResult           *CheckResult    `json:"check_result,omitempty"`
}

// MutationReceipt records one change to the list.
type MutationReceipt struct {
	_              [0]func()
	Revision       int64     `json:"revision"`
	Operation      string    `json:"operation"`
	GoalID         string    `json:"goal_id"`
	Index          int       `json:"index"`
	Phase          string    `json:"phase"`
	Source         string    `json:"source"` // model | person
	ActiveGoalID   string    `json:"active_goal_id,omitempty"`
	PreviousStatus string    `json:"previous_status,omitempty"`
	NewStatus      string    `json:"new_status,omitempty"`
	Reason         string    `json:"reason,omitempty"`
	At             time.Time `json:"at"`
	// HadPersonCheck marks a goal skipped or deleted with the person's check
	// not passed (PRD-064).
	HadPersonCheck bool `json:"had_person_check,omitempty"`
}

// GoalList is goal-flow's operational goal list: order is schedule order.
type GoalList struct {
	Goals    []Goal            `json:"goals"`
	ActiveID string            `json:"active_goal_id,omitempty"`
	Revision int64             `json:"revision"`
	Receipts []MutationReceipt `json:"receipts"`
}

// Limits bound the list (settings goalFlow.limits, 026). Inputs over a
// limit are rejected, never truncated.
type Limits struct {
	MaxGoals    int
	MaxGoalText int
	MaxSummary  int
	MaxFiles    int
	MaxFilePath int
	MaxReason   int
	MaxReceipts int
}

// DefaultLimits are PRD-020's defaults.
var DefaultLimits = Limits{
	MaxGoals: 1000, MaxGoalText: 4096, MaxSummary: 16384, MaxFiles: 256,
	MaxFilePath: 1024, MaxReason: 2048, MaxReceipts: 128,
}

// Index is the position of goal id, or -1.
//
//go:noinline
func (l *GoalList) Index(id string) int {
	for i := range l.Goals {
		if l.Goals[i].ID == id {
			return i
		}
	}
	return -1
}

// Active is the active goal, or nil.
//
//go:noinline
func (l *GoalList) Active() *Goal {
	if i := l.Index(l.ActiveID); i >= 0 {
		return &l.Goals[i]
	}
	return nil
}

// Unresolved counts goals that are not terminal.
//
//go:noinline
func (l *GoalList) Unresolved() int {
	n := 0
	for i := range l.Goals {
		if !l.Goals[i].Status.Terminal() {
			n++
		}
	}
	return n
}

// Live counts goals that are not deleted (for limits and positions).
//
//go:noinline
func (l *GoalList) Live() int {
	n := 0
	for i := range l.Goals {
		if l.Goals[i].Status != GoalDeleted {
			n++
		}
	}
	return n
}

// Counts tallies goals by status.
func (l *GoalList) Counts() map[GoalStatus]int {
	m := map[GoalStatus]int{}
	for i := range l.Goals {
		m[l.Goals[i].Status]++
	}
	return m
}

// nextSchedulable is the goal to activate next: the first pending goal,
// else the first postponed one (deferred until the others have run).
//
//go:noinline
func (l *GoalList) nextSchedulable() int {
	for i := range l.Goals {
		if l.Goals[i].Status == GoalPending {
			return i
		}
	}
	for i := range l.Goals {
		if l.Goals[i].Status == GoalPostponed {
			return i
		}
	}
	return -1
}

// activateNext makes the next schedulable goal active; false when none.
//
//go:noinline
func (l *GoalList) activateNext() bool {
	l.ActiveID = ""
	i := l.nextSchedulable()
	if i < 0 {
		return false
	}
	l.Goals[i].Status = GoalActive
	l.ActiveID = l.Goals[i].ID
	return true
}

// Validate checks PRD-020's invariants 1–4 (5 depends on the phase and is
// checked by the flow).
func (l *GoalList) Validate(lim Limits) error {
	seen := map[string]bool{}
	active := 0
	requests := 0
	for i := range l.Goals {
		g := &l.Goals[i]
		if g.ID == "" || seen[g.ID] {
			return errs.Errorf("goal %d: empty or duplicate id %q", i+1, g.ID)
		}
		seen[g.ID] = true
		if strings.TrimSpace(g.Text) == "" || utf8.RuneCountInString(g.Text) > lim.MaxGoalText {
			return errs.Errorf("goal %s: text empty or over the limit", g.ID)
		}
		if !g.Status.valid() {
			return errs.Errorf("goal %s: unknown status %q", g.ID, g.Status)
		}
		if g.Check != nil {
			if err := g.Check.validate(); err != nil {
				return errs.Errorf("goal %s: %w", g.ID, err)
			}
		}
		if g.Status == GoalActive {
			active++
			if g.ID != l.ActiveID {
				return errs.Errorf("goal %s is active but active_goal_id is %q", g.ID, l.ActiveID)
			}
		}
		if g.ControlRequest != nil {
			requests++
			if g.ID != l.ActiveID {
				return errs.Errorf("goal %s has a control request but is not active", g.ID)
			}
		}
	}
	if active > 1 || requests > 1 {
		return errors.New("more than one active goal or control request")
	}
	if l.ActiveID != "" && active != 1 {
		return errs.Errorf("active_goal_id %q does not name an active goal", l.ActiveID)
	}
	var last int64
	for _, r := range l.Receipts {
		if r.Revision <= last || r.Revision > l.Revision {
			return errs.Errorf("receipt revision %d out of order", r.Revision)
		}
		last = r.Revision
		if r.GoalID != "" && !seen[r.GoalID] {
			return errs.Errorf("receipt names unknown goal %q", r.GoalID)
		}
	}
	return nil
}

// clone is a deep copy, the snapshot a failed mutation restores.
func (l GoalList) clone() GoalList {
	c := l
	c.Goals = make([]Goal, len(l.Goals))
	for i, g := range l.Goals {
		g.Files = append([]string(nil), g.Files...)
		if g.ControlRequest != nil {
			cr := *g.ControlRequest
			g.ControlRequest = &cr
		}
		if g.Check != nil {
			ck := *g.Check
			g.Check = &ck
		}
		if g.CheckResult != nil {
			res := *g.CheckResult
			g.CheckResult = &res
		}
		c.Goals[i] = g
	}
	c.Receipts = append([]MutationReceipt(nil), l.Receipts...)
	return c
}

// MarshalJSON keeps empty slices as [] for clients.
func (l GoalList) MarshalJSON() ([]byte, error) {
	type plain GoalList
	p := plain(l)
	if p.Goals == nil {
		p.Goals = []Goal{}
	}
	if p.Receipts == nil {
		p.Receipts = []MutationReceipt{}
	}
	return json.Marshal(p)
}

// position is the 1-based position among goals that are not deleted.
//
//go:noinline
func (l *GoalList) position(id string) int {
	n := 0
	for i := range l.Goals {
		if l.Goals[i].Status == GoalDeleted {
			continue
		}
		n++
		if l.Goals[i].ID == id {
			return n
		}
	}
	return 0
}

// Render is the list as the model sees it (020 §7), windowed around the
// active goal unless all is set.
func (l *GoalList) Render(all bool) string {
	var b calls.Builder
	fmt.Fprintf(&b, "Goal list (revision %d):\n", l.Revision)
	var shown []int
	for i := range l.Goals {
		if l.Goals[i].Status != GoalDeleted {
			shown = append(shown, i)
		}
	}
	lo, hi := 0, len(shown)
	if !all && len(shown) > 41 {
		at := 0
		for k, i := range shown {
			if l.Goals[i].ID == l.ActiveID {
				at = k
			}
		}
		lo, hi = max(0, at-20), min(len(shown), at+21)
	}
	if lo > 0 {
		fmt.Fprintf(&b, "… %d earlier goals\n", lo)
	}
	for k := lo; k < hi; k++ {
		g := &l.Goals[shown[k]]
		fmt.Fprintf(&b, "%d. [%s] [%s] %s", k+1, g.ID, g.Status, oneLine(g.Text))
		if g.Check != nil {
			fmt.Fprintf(&b, " (check by %s: %s)", g.Check.Source, clipTo(oneLine(g.Check.Command), 200))
		}
		b.WriteString("\n")
	}
	if hi < len(shown) {
		fmt.Fprintf(&b, "… %d later goals\n", len(shown)-hi)
	}
	c := l.Counts()
	var parts []string
	for _, s := range []GoalStatus{GoalVerified, GoalActive, GoalPending, GoalPostponed, GoalSkipped, GoalDeleted} {
		if c[s] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c[s], s))
		}
	}
	if len(parts) == 0 {
		parts = []string{"none"}
	}
	b.WriteString("goals: " + strings.Join(parts, ", "))
	return b.String()
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
