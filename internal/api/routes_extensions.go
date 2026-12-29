package api

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/skills"
)

// SkillList is the GET /v1/skills response.
type SkillList struct {
	Skills []skills.Skill `json:"skills"`
	// Problems names skills that could not be loaded (bad frontmatter…).
	Problems []string `json:"problems,omitempty"`
	// Locked: the administrator lets skills come from plugins only.
	Locked bool `json:"locked,omitempty"`
	// Uses is how often each ran; nil on a shared server, which does not count.
	Uses *skills.Uses `json:"uses,omitempty"`
}

// MCPList is the GET /v1/mcp response.
type MCPList struct {
	Servers []mcp.Status `json:"servers"`
	// Error is set when the configuration could not be read.
	Error string `json:"error,omitempty"`
}

// AgentDefinitionList is the GET /v1/agent-definitions response.
type AgentDefinitionList struct {
	Definitions []agentdefs.Definition `json:"definitions"`
	// Problems names files that could not be used.
	Problems []string `json:"problems,omitempty"`
}

// HookList is the GET /v1/hooks response: each settings file's hooks, what
// was decided about them, and how many wait for a decision. Deciding is
// done on this machine (`onlybash hooks approve`), never over the API.
type HookList struct {
	hooks.Set
	Pending int `json:"pending"`
}

// Folders are those of a conversation's --plugin-dir and --add-dir, honoured
// like its project's, and its --setting-sources.
type Folders struct {
	Plugins, Added []string
	Sources        string
}

// Extensions serves the skills and MCP servers a run would get for a
// project directory ("" = none; honoured only where the server allows it).
type Extensions interface {
	Skills(ctx context.Context, projectDir, session string, more Folders) SkillList
	// MCP connects again first to the server called reconnect, or for "all"
	// to those that are not connected. pluginDirs are the --plugin-dir folders
	// of a conversation, honoured like projectDir.
	MCP(ctx context.Context, projectDir, reconnect string, pluginDirs []string) MCPList
	AgentDefinitions(ctx context.Context, projectDir string, more Folders) AgentDefinitionList
	Hooks(ctx context.Context, projectDir string) HookList
	// MainAgent looks an agent up for a conversation that is to run as it.
	MainAgent(ctx context.Context, in *agentdefs.MainRequest) (*agentdefs.Main, error)
	// Opened keeps the flags of a terminal that opened a conversation.
	Opened(ctx context.Context, sessionID string, flags map[string]string) error
}

// SetExtensions installs the source for GET /v1/skills and GET /v1/mcp.
func (s *Server) SetExtensions(x Extensions) { s.extensions = x }

func (s *Server) mountExtensionRoutes(r chi.Router) {
	r.Get("/skills", func(w http.ResponseWriter, r *http.Request) {
		out := SkillList{Skills: []skills.Skill{}}
		if s.extensions != nil {
			q := r.URL.Query()
			out = s.extensions.Skills(r.Context(), q.Get("project_dir"), q.Get("session_id"), Folders{q["plugin_dir"], q["add_dir"], q.Get("setting_sources")})
		}
		writeJSON(w, http.StatusOK, out)
	})
	r.Get("/agent-definitions", func(w http.ResponseWriter, r *http.Request) {
		out := AgentDefinitionList{Definitions: []agentdefs.Definition{}}
		if s.extensions != nil {
			q := r.URL.Query()
			out = s.extensions.AgentDefinitions(r.Context(), q.Get("project_dir"), Folders{q["plugin_dir"], q["add_dir"], q.Get("setting_sources")})
		}
		writeJSON(w, http.StatusOK, out)
	})
	r.Post("/agent-definitions/main", func(w http.ResponseWriter, r *http.Request) {
		var in agentdefs.MainRequest
		err := decodeJSON(w, r, &in)
		if err == nil && s.extensions == nil {
			err = errNotFound("this server has no agent definitions")
		}
		var out *agentdefs.Main
		if err == nil {
			if out, err = s.extensions.MainAgent(r.Context(), &in); err != nil {
				err = errBadRequest(err.Error())
			}
		}
		if err != nil {
			respondError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	})
	r.Get("/hooks", func(w http.ResponseWriter, r *http.Request) {
		out := HookList{Set: hooks.Set{Sources: []hooks.Source{}}}
		if s.extensions != nil {
			out = s.extensions.Hooks(r.Context(), r.URL.Query().Get("project_dir"))
		}
		writeJSON(w, http.StatusOK, out)
	})
	servers := func(w http.ResponseWriter, r *http.Request) {
		out := MCPList{Servers: []mcp.Status{}}
		if s.extensions != nil {
			q := r.URL.Query()
			out = s.extensions.MCP(r.Context(), q.Get("project_dir"), chi.URLParam(r, "server"), q["plugin_dir"])
		}
		writeJSON(w, http.StatusOK, out)
	}
	r.Get("/mcp", servers)
	r.Post("/mcp/{server}/reconnect", servers)
}
