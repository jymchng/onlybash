package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/termtext"
)

// approval is a core.Approval as a browser sees it.
type approval struct {
	ID          string     `json:"approval_id"`
	TaskID      string     `json:"task_id"`
	SessionID   string     `json:"session_id,omitempty"`
	Action      string     `json:"action"`
	Detail      string     `json:"detail,omitempty"`
	State       string     `json:"state"`
	RequestedAt time.Time  `json:"requested_at"`
	Kind        string     `json:"kind,omitempty"`
	Questions   []question `json:"questions,omitempty"`
	// InTerminal says that the browser cannot allow it at all.
	InTerminal bool `json:"in_terminal,omitempty"`
}

// question is a core.Question without the choices a browser may not make.
type question struct {
	Question       string   `json:"question"`
	Header         string   `json:"header"`
	Options        []option `json:"options"`
	MultiSelect    bool     `json:"multiSelect"`
	Kind           string   `json:"kind,omitempty"`
	From           string   `json:"from,omitempty"`
	Closed         bool     `json:"closed,omitempty"`
	Action         string   `json:"action,omitempty"`
	TimeoutSeconds int      `json:"timeout_seconds,omitempty"`
	// InTerminal says that the terminal offers more choices.
	InTerminal bool `json:"in_terminal,omitempty"`
}

type option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Comment     bool   `json:"comment,omitempty"`
	Selected    bool   `json:"selected,omitempty"`
	// Confirm is what to ask before this choice is sent, "" for nothing.
	Confirm string `json:"confirm,omitempty"`

	raw string // the label as the daemon knows it
}

// visible is text with everything that could hide a part of it written out,
// as the terminal shows it.
func visible(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = termtext.Printable(strings.ReplaceAll(l, "\t", "    "))
	}
	return strings.Join(lines, "\n")
}

func viewApproval(a *core.Approval) approval {
	v := approval{ID: a.ID, TaskID: a.TaskID, SessionID: a.SessionID, Action: visible(a.Action), State: a.State, RequestedAt: a.RequestedAt, Kind: a.Kind}
	if a.Kind != core.ApprovalKindQuestion {
		v.Detail, v.InTerminal = visible(a.Detail), true
		return v
	}
	v.Questions = viewQuestions(a.Questions)
	return v
}

func viewQuestions(qs []core.Question) []question {
	out := make([]question, len(qs))
	for i := range qs {
		out[i] = viewQuestion(&qs[i])
	}
	return out
}

// knownKind reports a kind of question whose answers are understood here.
func knownKind(kind string) bool {
	return kind == "" || kind == core.QuestionPermission || kind == core.QuestionPlan || kind == core.QuestionServer
}

// viewQuestion leaves out every choice that the runtime did not mark as one for
// this action only. A choice added later is left out until it says so.
func viewQuestion(q *core.Question) question {
	v := question{Question: visible(q.Question), Header: visible(q.Header), Options: []option{}, MultiSelect: q.MultiSelect, Kind: q.Kind,
		From: visible(q.From), Closed: q.Closed || !takesWords(q), Action: q.Action, TimeoutSeconds: q.TimeoutSeconds}
	for _, o := range q.Options {
		if q.Kind != "" && (!knownKind(q.Kind) || o.Scope != core.ScopeOnce && o.Scope != core.ScopeNo) {
			v.InTerminal = true
			continue
		}
		w := option{Label: visible(o.Label), Description: visible(o.Description), Comment: o.Comment, Selected: o.Selected, raw: o.Label}
		if q.Kind != "" && o.Scope == core.ScopeOnce {
			w.Confirm = confirmation(q)
		}
		v.Options = append(v.Options, w)
	}
	v.InTerminal = v.InTerminal || !knownKind(q.Kind)
	return v
}

func confirmation(q *core.Question) string {
	switch {
	case q.Action == "critical_removal":
		return "This deletes for good. Let it run?"
	case q.Action == "bash_unsandboxed":
		return "This runs outside the sandbox. Let it run?"
	case q.Action == "auto_mode_block":
		return "Auto mode blocked this. Let it run?"
	case q.Kind == core.QuestionPlan:
		return "Let OnlyBash carry out this plan?"
	case q.Kind == core.QuestionServer:
		return "Send this to the MCP server " + visible(q.From) + "?"
	}
	return "Let it run?"
}

// takesWords reports whether a question can be answered with the person's own
// words.
func takesWords(q *core.Question) bool {
	return !q.Closed && knownKind(q.Kind) && q.Kind != core.QuestionPermission
}

func notOffered() *problem {
	return refuse(http.StatusForbidden, "not_from_browser", "This answer cannot be given from a browser. Use the terminal.")
}

// pick turns what a browser sent for q into the daemon's words. asks is what
// has to be confirmed first.
func pick(q *core.Question, given string) (a, asks string, err error) {
	given = strings.TrimSpace(given)
	v := viewQuestion(q)
	match := func(label string) *option {
		if i := slices.IndexFunc(v.Options, func(o option) bool { return strings.TrimSpace(o.Label) == label }); i >= 0 {
			return &v.Options[i]
		}
		return nil
	}
	if o := match(given); o != nil && !q.MultiSelect {
		return o.raw, o.Confirm, nil
	}
	if q.MultiSelect {
		if labels, ok := split(given, v.Options); ok {
			raw := make([]string, len(labels))
			for i, o := range labels {
				raw[i] = o.raw
				if o.Confirm != "" {
					asks = o.Confirm
				}
			}
			return strings.Join(raw, ", "), asks, nil
		}
	}
	if !takesWords(q) || given == "" {
		return "", "", notOffered()
	}
	// The person's own words may not be those of a choice that was left out.
	if q.Kind != "" && slices.ContainsFunc(q.Options, func(o core.QuestionOption) bool {
		return plain(o.Label) == plain(given)
	}) {
		return "", "", notOffered()
	}
	return given, "", nil
}

// plain is s for a comparison that a changed space or letter does not evade.
func plain(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// split finds the choices that given lists, joined with ", " in their order. A
// label may have a comma itself.
func split(given string, opts []option) ([]option, bool) {
	for i := range opts {
		label := strings.TrimSpace(opts[i].Label)
		if given == label {
			return opts[i : i+1], true
		}
		if rest, ok := strings.CutPrefix(given, label+", "); ok && label != "" {
			if more, ok := split(rest, opts[i+1:]); ok {
				return append([]option{opts[i]}, more...), true
			}
		}
	}
	return nil, false
}

// answers turns a browser's answers to a into the daemon's.
func answers(a *core.Approval, given map[string]string, comment string) (out map[string]string, asks string, err error) {
	if a.Kind != core.ApprovalKindQuestion {
		return nil, "", notOffered()
	}
	out = map[string]string{}
	for i := range a.Questions {
		q := &a.Questions[i]
		shown := visible(q.Question)
		g, ok := given[shown]
		if !ok {
			return nil, "", refuse(http.StatusBadRequest, "invalid_request", "A question has no answer.")
		}
		if _, twice := out[q.Question]; twice {
			return nil, "", notOffered() // two that look alike
		}
		raw, c, err := pick(q, g)
		if err != nil {
			return nil, "", err
		}
		out[q.Question] = raw
		if c != "" {
			asks = c
		}
	}
	if len(given) != len(a.Questions) {
		return nil, "", refuse(http.StatusBadRequest, "invalid_request", "There is an answer to something that was not asked.")
	}
	if len(comment) > 10_000 {
		return nil, "", refuse(http.StatusRequestEntityTooLarge, "too_large", "The comment is too long.")
	}
	return out, asks, nil
}

// viewEvent is ev as a browser may see it: what is asked has only the choices
// that a browser can make.
func viewEvent(ev *core.Event) *core.Event {
	if ev.Type != "question.asked" {
		return ev
	}
	v := *ev
	v.Data = map[string]any{"approval_id": ev.Data["approval_id"]}
	b, err := json.Marshal(ev.Data["questions"])
	var qs []core.Question
	if err == nil && json.Unmarshal(b, &qs) == nil {
		v.Data["questions"] = viewQuestions(qs)
	}
	return &v
}
