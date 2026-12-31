package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/server"
)

// What a person sets and looks up for one conversation: its name, its model
// and effort, and what it cost.

const (
	maxTitle  = 120 // bytes, as the daemon has it
	effortKey = "effort"
)

type about struct {
	Title string `json:"title,omitempty"`
	Model string `json:"model,omitempty"`
	// Models are what the conversation can be switched to: those that its
	// provider offers and the settings allow.
	Models   []string `json:"models"`
	Provider string   `json:"provider,omitempty"`
	// NoModels is why there are none.
	NoModels string `json:"no_models,omitempty"`
	// Effort is the last turn's, "" for the model's own.
	Effort  string   `json:"effort,omitempty"`
	Efforts []string `json:"efforts"`
	// EffortFixed: a variable of the terminal's sets it, and nothing else can.
	EffortFixed bool   `json:"effort_fixed,omitempty"`
	CannotSend  string `json:"cannot_send,omitempty"` // then neither can be changed
	Cost        cost   `json:"cost"`
}

// cost is of all turns that have ended, with their agents.
type cost struct {
	Turns  int `json:"turns"`
	Tokens int `json:"tokens"`
	// USD is absent when nothing had a price, and Unpriced are the tokens that
	// it does not count.
	USD      *float64 `json:"usd,omitempty"`
	Unpriced int      `json:"unpriced,omitempty"`
}

func costOf(tasks []*core.Task) (c cost) {
	usd, priced := 0.0, false
	for _, t := range tasks {
		if !t.State.Terminal() {
			continue
		}
		c.Turns++
		if t.Spent == nil {
			continue
		}
		c.Tokens += int(t.Spent.Tokens)
		c.Unpriced += int(t.Spent.UnpricedTokens)
		if t.Spent.CostUSD != nil {
			usd, priced = usd+*t.Spent.CostUSD, priced || t.Spent.Tokens > 0
		}
		if t.Spent.OthersUSD > 0 {
			usd, priced = usd+t.Spent.OthersUSD, true
		}
	}
	if priced {
		c.USD = &usd
	}
	return c
}

// about is GET /web/sessions/{id}/about.
func (s *Server) about(w http.ResponseWriter, r *http.Request) error {
	sess, tasks, err := s.conversation(r)
	if err != nil {
		return err
	}
	out := about{Title: sess.Title, Models: []string{}, Efforts: model.EffortLevels, Cost: costOf(tasks)}
	_, out.CannotSend = maySend(sess, tasks)
	agent, _, meta, _ := server.BrowserTurn(tasks)
	out.Effort, out.EffortFixed = meta[effortKey], meta[runtime.EffortFixedKey] == "true"
	if e := out.Effort; e != "" && !model.KnownEffort(e) && isEffort(e) {
		out.Efforts = append(slices.Clone(out.Efforts), e) // a level of the person's own stays choosable
	}
	out.Provider, out.Model, out.Models, err = s.models(r.Context(), sess.ID, agent)
	if err != nil {
		out.NoModels = "The models could not be read."
	}
	if out.Models == nil {
		out.Models = []string{}
	}
	answer(w, http.StatusOK, out)
	return nil
}

func (s *Server) conversation(r *http.Request) (*core.Session, []*core.Task, error) {
	sess, err := s.api.GetSession(r.Context(), r.PathValue("id"))
	if err != nil {
		return nil, nil, err
	}
	tasks, err := s.turns(r.Context(), sess.ID)
	return sess, tasks, err
}

// models are the conversation's provider, its model and what else that
// provider offers. Another provider would get all that was said, so a person
// changes to one in the terminal.
func (s *Server) models(ctx context.Context, session, agent string) (provider, now string, all []string, err error) {
	provider, now = s.api.ConversationModel(ctx, session, agent)
	cat, err := s.api.FindModels(ctx, "off")
	if err != nil {
		return provider, now, nil, err
	}
	if provider == "" {
		provider = cat.Provider
	}
	if now == "" && provider == cat.Provider {
		now = cat.Model
	}
	for _, p := range cat.Providers {
		if p.Name == provider {
			all = p.Models
		}
	}
	return provider, now, all, nil
}

// rename is POST /web/sessions/{id}/title. "" gives the name back that the
// first words make.
func (s *Server) rename(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Title *string `json:"title"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.Title == nil {
		return refuse(http.StatusBadRequest, "invalid_request", "The title is missing.")
	}
	title := strings.Join(strings.Fields(visible(*in.Title)), " ")
	if len(title) > maxTitle {
		return refuse(http.StatusBadRequest, "too_long", "The name is too long: at most 120 letters, fewer when they are not English.")
	}
	if err := s.api.RenameSession(r.Context(), r.PathValue("id"), title); err != nil {
		return err
	}
	answer(w, http.StatusOK, map[string]string{"title": title})
	return nil
}

// setModel is POST /web/sessions/{id}/model: from the next turn on. The hooks
// around a switch run as they do for the terminal's, and one can ask.
func (s *Server) setModel(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Model     string `json:"model"`
		Confirmed bool   `json:"confirmed"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if in.Model == "" || utf8.RuneCountInString(in.Model) > maxQuery {
		return refuse(http.StatusBadRequest, "invalid_request", "The model is missing.")
	}
	sess, tasks, err := s.conversation(r)
	if err != nil {
		return err
	}
	if _, why := maySend(sess, tasks); why != "" {
		return refuse(http.StatusForbidden, "not_from_browser", why)
	}
	agent, _, _, _ := server.BrowserTurn(tasks)
	provider, now, all, err := s.models(r.Context(), sess.ID, agent)
	if err != nil {
		return err
	}
	if !slices.Contains(all, in.Model) {
		return refuse(http.StatusForbidden, "not_offered", "This conversation cannot use that model from here. Choose it in the terminal with /model.")
	}
	var said []string
	if in.Model != now {
		said, err = s.api.SwitchModel(r.Context(), sess.ID, map[string]any{"model": in.Model, "provider": provider, "source": "picker", "confirmed": in.Confirmed})
		if ask := client.AsksToSwitch(err); ask != "" {
			return refuse(http.StatusConflict, "confirm_required", visible(ask))
		}
		var no *client.APIError
		if errors.As(err, &no) { // a hook can have written it
			no.Message = visible(no.Message)
		}
		if err != nil {
			return err
		}
	}
	for i := range said {
		said[i] = visible(said[i])
	}
	answer(w, http.StatusOK, map[string]any{"model": in.Model, "messages": append([]string{}, said...)})
	return nil
}

// withEffort puts the effort that a person chose in the page into what a turn
// runs with. The turns after it have it from this one.
func withEffort(meta map[string]string, effort string) error {
	switch {
	case effort == "":
		return nil
	case effort != "auto" && !isEffort(effort):
		return refuse(http.StatusBadRequest, "invalid_request", "The effort: "+model.EffortProblem(effort)+", or auto.")
	case meta[runtime.EffortFixedKey] == "true":
		return refuse(http.StatusConflict, "effort_fixed", "The effort of this conversation is set by a variable of its terminal.")
	}
	delete(meta, runtime.UltracodeKey) // it is an effort of its own
	delete(meta, effortKey)
	if effort != "auto" {
		meta[effortKey] = effort
	}
	return nil
}

func isEffort(word string) bool {
	level, _ := model.ReadEffort(word)
	return level == word
}
