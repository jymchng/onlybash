package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/teamtask"
)

// The plan of a conversation and its task list, for a page that is opened
// after they were written.

const maxPlan = 100_000 // characters

type todo struct {
	Content string `json:"content"`
	Status  string `json:"status"`
	Owner   string `json:"owner,omitempty"` // of a list shared with agents
}

type planned struct {
	Plan string `json:"plan,omitempty"`
	// Answer is what the person said to it: approved or declined, "" while it
	// waits.
	Answer string `json:"answer,omitempty"`
	Todos  []todo `json:"todos"`
}

// plan is GET /web/sessions/{id}/plan.
func (s *Server) plan(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("id")
	if _, err := s.api.GetSession(r.Context(), id); err != nil {
		return err
	}
	var p plans
	if err := s.api.EachTranscriptEntry(r.Context(), id, p.read); err != nil && !isGone(err) { // none yet: its first turn begins
		return err
	}
	out := p.out()
	team, err := s.api.TeamTasks(r.Context(), id)
	if err != nil {
		return err
	}
	if len(team) > 0 {
		out.Todos = teamTodos(team)
	}
	answer(w, http.StatusOK, out)
	return nil
}

func isGone(err error) bool {
	var api *client.APIError
	return errors.As(err, &api) && api.Status == http.StatusNotFound
}

func teamTodos(team []*teamtask.Task) []todo {
	out := make([]todo, len(team))
	for i, t := range team {
		out[i] = todo{Content: visible(t.Subject), Status: t.Status, Owner: visible(t.Owner)}
	}
	return out
}

// plans finds the last plan and the last list while a transcript goes by.
type plans struct {
	call         string // of the last plan
	plan, answer string
	list         string // the call of the last list
	todos, was   []runtime.TodoItem
}

func (p *plans) read(dec *json.Decoder) error {
	var e struct {
		Role       string `json:"role"`
		Name       string `json:"name"`
		Content    string `json:"content"`
		ToolCallID string `json:"tool_call_id"`
		ToolCalls  []call `json:"tool_calls"`
	}
	if err := dec.Decode(&e); err != nil {
		return err
	}
	for _, c := range e.ToolCalls {
		switch c.Name {
		case "exit_plan_mode":
			var args struct{ Plan string }
			if json.Unmarshal([]byte(c.Arguments), &args) == nil && strings.TrimSpace(args.Plan) != "" {
				p.call, p.plan, p.answer = c.ID, strings.TrimSpace(args.Plan), ""
			}
		case "todo_write":
			var args struct{ Todos []runtime.TodoItem }
			if json.Unmarshal([]byte(c.Arguments), &args) == nil {
				p.list, p.was, p.todos = c.ID, p.todos, args.Todos
			}
		}
	}
	if e.Role != "tool" {
		return nil
	}
	var res struct {
		Approved bool   `json:"approved"`
		Error    string `json:"error"`
	}
	_ = json.Unmarshal([]byte(e.Content), &res)
	switch {
	case p.call != "" && e.ToolCallID == p.call:
		p.answer = map[bool]string{true: "approved", false: "declined"}[res.Approved]
		if changed := runtime.ChangedPlanIn(e.Content); changed != "" { // as the person left it
			p.plan = changed
		}
	case p.list != "" && e.ToolCallID == p.list && res.Error != "": // it was not taken
		p.todos = p.was
	}
	return nil
}

func (p *plans) out() planned {
	out := planned{Plan: visible(p.plan), Answer: p.answer, Todos: []todo{}}
	if r := []rune(out.Plan); len(r) > maxPlan {
		out.Plan = string(r[:maxPlan]) + "…"
	}
	for _, t := range p.todos {
		out.Todos = append(out.Todos, todo{Content: visible(t.Content), Status: t.Status})
	}
	return out
}
