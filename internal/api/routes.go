package api

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// newServer builds the route table. It is extended by routes_*.go files.
func newServer(deps Deps) *Server {
	s := &Server{deps: deps, notes: newNotificationHub()}

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(requestID)

	r.Get("/healthz", s.handleHealth)

	r.Route("/v1", func(r chi.Router) {
		if deps.Config != nil && deps.Config.APIToken != "" {
			r.Use(s.requireAuth)
		}
		r.Get("/runtime/info", s.handleRuntimeInfo)
		r.Get("/events/stream", s.streamNotifications)
		s.mountRoutes(r)
	})

	s.mux = r
	return s
}

// mountRoutes installs every API group. Each group lives in its own file.
func (s *Server) mountRoutes(r chi.Router) {
	s.mountAgentRoutes(r)
	s.mountModelRoutes(r)
	s.mountExtensionRoutes(r)
	s.mountShellRoutes(r)
	s.mountSessionRoutes(r)
	s.mountTaskRoutes(r)
	s.mountApprovalRoutes(r)
	s.mountArtifactRoutes(r)
	s.mountFabricRoutes(r)
	s.mountRemoteRoutes(r)
	s.mountWorkflowRoutes(r)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	components := map[string]string{}
	if s.deps.Store != nil {
		if err := s.deps.Store.Ping(r.Context()); err != nil {
			status = "degraded"
			components["store"] = err.Error()
		} else {
			components["store"] = "ok"
		}
	}
	if s.deps.Fabric != nil {
		components["fabric"] = "ok"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":     status,
		"version":    s.deps.Version,
		"components": components,
	})
}

func (s *Server) handleRuntimeInfo(w http.ResponseWriter, r *http.Request) {
	machine := ""
	if s.deps.Config != nil {
		machine = s.deps.Config.MachineID
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":      s.deps.Version,
		"provider":     s.deps.Provider,
		"runtime":      "freehand",
		"transport":    transportName(s.deps),
		"api_version":  APIVersion,
		"machine_id":   machine,
		"capabilities": Capabilities,
	})
}

func transportName(d Deps) string {
	if d.Config == nil {
		return "unknown"
	}
	return d.Config.Transport
}

func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := middleware.GetReqID(r.Context())
		if id != "" {
			w.Header().Set("X-Request-Id", id)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	want := "Bearer " + s.deps.Config.APIToken
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != want {
			writeJSON(w, http.StatusUnauthorized, errorBody("unauthorized", "missing or invalid bearer token", middleware.GetReqID(r.Context())))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func errorBody(code, msg, reqID string) map[string]any {
	e := map[string]any{"code": code, "message": msg}
	if reqID != "" {
		e["request_id"] = reqID
	}
	return map[string]any{"error": e}
}
