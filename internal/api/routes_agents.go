package api

import (
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/store"
)

// agentCreate is the request body for creating an agent.
type agentCreate struct {
	Name         string                `json:"name"`
	Description  string                `json:"description"`
	Model        string                `json:"model"`
	Provider     string                `json:"provider"`
	Runtime      string                `json:"runtime"`
	Capabilities []string              `json:"capabilities"`
	SystemPrompt string                `json:"system_prompt"`
	Execution    *core.ExecutionConfig `json:"execution"`
	Sandbox      *core.SandboxConfig   `json:"sandbox"`
	Labels       map[string]string     `json:"labels"`
}

// agentUpdate is the request body for PATCH /v1/agents/{id}.
type agentUpdate struct {
	Name         *string               `json:"name"`
	Description  *string               `json:"description"`
	Model        *string               `json:"model"`
	Provider     *string               `json:"provider"`
	SystemPrompt *string               `json:"system_prompt"`
	Capabilities *[]string             `json:"capabilities"`
	Execution    *core.ExecutionConfig `json:"execution"`
	Sandbox      *core.SandboxConfig   `json:"sandbox"`
	Labels       *map[string]string    `json:"labels"`
	Version      int64                 `json:"version"`
}

func (s *Server) mountAgentRoutes(r chi.Router) {
	r.Post("/agents", s.createAgent)
	r.Get("/agents", s.listAgents)
	r.Get("/agents/{agent_id}", s.getAgent)
	r.Patch("/agents/{agent_id}", s.updateAgent)
	r.Delete("/agents/{agent_id}", s.deleteAgent)
}

func (s *Server) createAgent(w http.ResponseWriter, r *http.Request) {
	var in agentCreate
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if in.Name == "" {
		respondError(w, r, errBadRequest("name is required"))
		return
	}
	if in.Model == "" && s.defaultModel != nil {
		// No model named: the provider's default, or the first one its
		// catalogue lists (a ChatGPT plan decides what it offers).
		provider := in.Provider
		if cfg := s.providers(); provider == "" && cfg != nil {
			provider = cfg.Provider
		}
		var err error
		if in.Model, err = s.defaultModel(r.Context(), provider); err != nil {
			respondError(w, r, NewError(http.StatusBadRequest, "no_model", err.Error()))
			return
		}
	}
	if in.Model == "" {
		respondError(w, r, errBadRequest("model is required: name one, or set a default with `onlybash config set model <id>`"))
		return
	}

	execution := core.DefaultExecutionConfig()
	if in.Execution != nil {
		execution = *in.Execution
	}
	if execution.Mode == "" {
		execution.Mode = core.ModeAutonomous
	}
	mode, err := core.ParseAutonomyMode(string(execution.Mode))
	if err != nil {
		respondError(w, r, errUnprocessable(err.Error()))
		return
	}
	execution.Mode = mode
	if execution.ApprovalPolicy == "" {
		execution.ApprovalPolicy = core.ApprovalSensitive
	}

	sandboxCfg := core.SandboxConfig{Executor: "local"}
	if in.Sandbox != nil {
		sandboxCfg = *in.Sandbox
	}
	if sandboxCfg.Executor == "" {
		sandboxCfg.Executor = "local"
	}

	now := core.Now()
	agent := &core.Agent{
		ID:           core.NewID(core.PrefixAgent),
		Name:         in.Name,
		Description:  in.Description,
		Model:        in.Model,
		Provider:     in.Provider,
		Runtime:      firstNonEmpty(in.Runtime, core.RuntimeFreehand),
		Capabilities: in.Capabilities,
		SystemPrompt: in.SystemPrompt,
		Execution:    execution,
		Sandbox:      sandboxCfg,
		Labels:       in.Labels,
		Version:      1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if cfg := s.providers(); agent.Provider == "" && cfg != nil {
		agent.Provider = cfg.Provider
	}
	if err := s.deps.Store.CreateAgent(r.Context(), agent); err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, agentWithWarnings(agent))
}

// agentSaved is the answer to creating or changing an agent: the agent, and
// what it asks for that its executor will not do.
type agentSaved struct {
	*core.Agent
	Warnings []string `json:"warnings,omitempty"`
}

func agentWithWarnings(a *core.Agent) agentSaved {
	out := agentSaved{Agent: a}
	for _, l := range sandbox.UnenforcedForAgent(a.Sandbox.Executor, a.Sandbox) {
		out.Warnings = append(out.Warnings, fmt.Sprintf("sandbox.%s is not enforced by the local executor; the docker executor enforces it", l))
	}
	return out
}

func (s *Server) listAgents(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 0, maxListLimit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	labels, err := labelQuery(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	auto, err := queryBool(r, "auto", true)
	if err != nil {
		respondError(w, r, err)
		return
	}
	slim, err := queryBool(r, "slim", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	q, err := parseListQuery(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	f := store.AgentFilter{
		Name:        queryString(r, "name"),
		Label:       labels,
		ExcludeAuto: !auto,
		Descending:  q.desc,
		Page:        q.page,
		Limit:       limit,
	}
	agents, err := s.deps.Store.ListAgents(r.Context(), f)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if agents == nil {
		agents = []*core.Agent{}
	}
	next := nextCursor(agents, limit, q.desc, func(a *core.Agent) (time.Time, string) {
		return a.CreatedAt, a.ID
	})
	if slim {
		rows := make([]map[string]any, 0, len(agents))
		for _, a := range agents {
			row, err := slimObject(a, "system_prompt", "sandbox", "execution")
			if err != nil {
				respondError(w, r, err)
				return
			}
			rows = append(rows, row)
		}
		listPage(w, "agents", rows, next)
		return
	}
	listPage(w, "agents", agents, next)
}

func (s *Server) getAgent(w http.ResponseWriter, r *http.Request) {
	agent, err := s.deps.Store.GetAgent(r.Context(), pathID(r, "agent_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, agent)
}

func (s *Server) updateAgent(w http.ResponseWriter, r *http.Request) {
	var in agentUpdate
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	agent, err := s.deps.Store.GetAgent(r.Context(), pathID(r, "agent_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	if in.Execution != nil || in.Sandbox != nil || in.SystemPrompt != nil || in.Capabilities != nil || in.Model != nil || in.Provider != nil {
		if err := s.decidesForAgent(r, agent.ID); err != nil {
			respondError(w, r, err)
			return
		}
	}
	if in.Version != 0 && in.Version != agent.Version {
		respondError(w, r, errConflict("version mismatch"))
		return
	}
	if in.Name != nil {
		if *in.Name == "" {
			respondError(w, r, errBadRequest("name must not be empty"))
			return
		}
		agent.Name = *in.Name
	}
	if in.Description != nil {
		agent.Description = *in.Description
	}
	if in.Model != nil {
		agent.Model = *in.Model
	}
	if in.Provider != nil {
		agent.Provider = *in.Provider
	}
	if in.SystemPrompt != nil {
		agent.SystemPrompt = *in.SystemPrompt
	}
	if in.Capabilities != nil {
		agent.Capabilities = *in.Capabilities
	}
	if in.Execution != nil {
		mode, err := core.ParseAutonomyMode(string(in.Execution.Mode))
		if err != nil {
			respondError(w, r, errUnprocessable(err.Error()))
			return
		}
		in.Execution.Mode = mode
		agent.Execution = *in.Execution
	}
	if in.Sandbox != nil {
		agent.Sandbox = *in.Sandbox
	}
	if in.Labels != nil {
		agent.Labels = *in.Labels
	}
	agent.UpdatedAt = core.Now()
	if err := s.deps.Store.UpdateAgent(r.Context(), agent, agent.Version); err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, agentWithWarnings(agent))
}

func (s *Server) deleteAgent(w http.ResponseWriter, r *http.Request) {
	if err := s.deps.Store.DeleteAgent(r.Context(), pathID(r, "agent_id")); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

//go:noinline
func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
