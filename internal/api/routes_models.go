package api

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/config"
)

// ModelCatalog is the GET /v1/models response: every provider the server can
// use and the models it offers.
type ModelCatalog struct {
	// Provider and Model are the server defaults for new agents.
	Provider  string           `json:"provider"`
	Model     string           `json:"model"`
	Providers []ProviderModels `json:"providers"`
	// Detecting: a look for the servers on this computer is under way; ask
	// again in a moment for what it finds.
	Detecting bool `json:"detecting,omitempty"`
}

// Values of GET /v1/models?detect=.
const (
	DetectNow = "now" // look again for the servers on this computer
	DetectOff = "off" // do not look, and leave them out
)

// ProviderModels is one provider in the catalog.
type ProviderModels struct {
	Name       string   `json:"name"`
	Title      string   `json:"title"`
	Active     bool     `json:"active"`
	Configured bool     `json:"configured"`
	Local      bool     `json:"local,omitempty"`
	KeyEnv     []string `json:"key_env,omitempty"`
	// Auth is how the provider authenticates: apiKey, optional, none or
	// chatgpt-oauth.
	Auth         string   `json:"auth,omitempty"`
	DefaultModel string   `json:"default_model,omitempty"`
	Models       []string `json:"models"`
	// Source is "live" (fetched from {baseUrl}/models) or "settings" (the
	// provider's "models" list).
	Source string `json:"source,omitempty"`
	Error  string `json:"error,omitempty"`
	// Reachable: something listens at this local server's address; Detected:
	// it answered as a model server. Absent when nobody has looked.
	Reachable *bool `json:"reachable,omitempty"`
	Detected  *bool `json:"detected,omitempty"`
	// Start is the command that starts a local server.
	Start string `json:"start,omitempty"`
	// NoVision are the models known to take no images: the provider's list
	// says so, or one refused an image since the daemon started.
	NoVision []string `json:"no_vision,omitempty"`
	// NoTools are the models that take no tools, as the provider's list says.
	NoTools []string `json:"no_tools,omitempty"`
}

// SetDefaultModel installs the resolver for agents created without a model.
// Its error says why there is none, for the person.
func (s *Server) SetDefaultModel(fn func(ctx context.Context, provider string) (string, error)) {
	s.defaultModel = fn
}

// SetProviderSettings installs the source of the providers as the settings
// files define them now; without it they are the ones of Deps.Config.
func (s *Server) SetProviderSettings(fn func() *config.Config) { s.providerSettings = fn }

// providers is the configuration to look providers up in, or nil.
//
//go:noinline
func (s *Server) providers() *config.Config {
	if s.providerSettings != nil {
		return s.providerSettings()
	}
	return s.deps.Config
}

// SetModelCatalog installs the catalog source for GET /v1/models.
func (s *Server) SetModelCatalog(fn func(ctx context.Context, detect string) ModelCatalog) {
	s.catalog = fn
}

func (s *Server) mountModelRoutes(r chi.Router) {
	r.Get("/models", s.handleListModels)
}

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	if s.catalog == nil {
		writeJSON(w, http.StatusOK, ModelCatalog{Providers: []ProviderModels{}})
		return
	}
	detect := r.URL.Query().Get("detect")
	if detect != "" && detect != DetectNow && detect != DetectOff {
		respondError(w, r, NewError(http.StatusBadRequest, "detect_invalid", "detect is now, off or left out"))
		return
	}
	writeJSON(w, http.StatusOK, s.catalog(r.Context(), detect))
}
