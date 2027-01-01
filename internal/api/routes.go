package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/model"
)

// newServer builds the route table. It is extended by routes_*.go files.
func newServer(deps Deps) *Server {
	s := &Server{deps: deps, notes: newNotificationHub(),
		began: time.Now(), load: load{maxRequests: defaultMaxRequests, maxStreams: defaultMaxStreams, maxTurns: defaultMaxTurns}}

	r := chi.NewRouter()
	r.Use(s.recoverer)

	r.Get("/healthz", s.handleHealth)

	r.Route("/v1", func(r chi.Router) {
		if deps.Config != nil && deps.Config.APIToken != "" {
			r.Use(s.requireAuth)
		}
		r.Use(s.limitLoad)
		r.Use(s.heardFrom)
		r.Get("/runtime/info", s.handleRuntimeInfo)
		r.Post("/runtime/handover", s.handleHandover)
		r.Get("/runtime/caller", s.handleCaller)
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
	s.mountScheduleRoutes(r)
	s.mountSpendingRoutes(r)
	r.Get("/cleanup", s.getCleanup)
	r.Get("/purge", s.getPurge)
	r.Post("/purge", s.postPurge)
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
	capabilities := Capabilities
	if s.turns != nil {
		capabilities = append(append([]string(nil), capabilities...), CapabilitySessionWake)
	}
	if s.deps.Config == nil || s.deps.Config.DBURL == "" { // else another server may run the turn
		capabilities = append(append([]string(nil), capabilities...), CapabilityFiles)
	}
	if s.daemon != nil {
		capabilities = append(append([]string(nil), capabilities...), CapabilityHandover)
	}
	provider := s.deps.Provider
	if s.providerSettings != nil {
		if cfg := s.providerSettings(); cfg != nil {
			provider = cfg.Provider
		}
	}
	info := map[string]any{
		"version":      s.deps.Version,
		"provider":     provider,
		"runtime":      "freehand",
		"transport":    transportName(s.deps),
		"api_version":  APIVersion,
		"machine_id":   machine,
		"capabilities": capabilities,
		"retries":      model.Retries(),
	}
	if s.schedules != nil {
		if n, next := s.schedules.Active(r.Context()); n > 0 {
			info["active_schedules"] = n
			if !next.IsZero() {
				info["next_schedule_at"] = next.UTC()
			}
		}
	}
	if d := s.daemon; d != nil {
		if d.BuildID != nil {
			info["build_id"] = d.BuildID()
		}
		if d.Activity != nil {
			info["running_tasks"], info["background_shells"] = d.Activity()
		}
		if d.Unsaved != nil {
			if reason, remedy := d.Unsaved(); reason != "" {
				info["unsaved"] = map[string]string{"reason": reason, "remedy": remedy}
			}
		}
	}
	writeJSON(w, http.StatusOK, info)
}

// handleHandover is POST /v1/runtime/handover (PRD-052): the daemon exits
// once no task or background shell runs, and the next client starts the
// binary it was launched with. Until then it takes new work as always. 404 on a server that is not a daemon.
func (s *Server) handleHandover(w http.ResponseWriter, r *http.Request) {
	d := s.daemon
	if d == nil || d.Handover == nil {
		respondError(w, r, errNotFound("handover"))
		return
	}
	already := d.Handover()
	out := map[string]any{"status": "draining", "already_requested": already, "retry_after_ms": handoverRetryMS}
	if d.Activity != nil {
		out["running_tasks"], out["background_shells"] = d.Activity()
	}
	writeJSON(w, http.StatusAccepted, out)
}

func transportName(d Deps) string {
	if d.Config == nil {
		return "unknown"
	}
	return d.Config.Transport
}

// recoverer answers a request whose handler panicked, and keeps the stack.
func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v) // net/http's way to drop a connection
			}
			pattern := ""
			if rc := chi.RouteContext(r.Context()); rc != nil {
				pattern = " " + rc.RoutePattern()
			}
			path := s.deps.Crashes.Panic("the request "+r.Method+pattern, v, debug.Stack())
			slog.Error("a request panicked", "method", r.Method, "route", pattern, "reason", crash.Reason(v), "log", path)
			if r.Header.Get("Connection") != "Upgrade" {
				writeJSON(w, http.StatusInternalServerError, errorBody("internal_error", crash.Sentence("this request", path)))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuth(next http.Handler) http.Handler {
	want := "Bearer " + s.deps.Config.APIToken
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != want {
			writeJSON(w, http.StatusUnauthorized, errorBody("unauthorized", "missing or invalid bearer token"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	calls.SetHeader(w.Header(), "Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

//go:noinline
func errorBody(code, msg string) map[string]any {
	return map[string]any{"error": map[string]any{"code": code, "message": msg}}
}

// handleCaller tells a program whether OnlyBash started it, before it lets
// someone decide something that lasts (startedby.Agent).
func (s *Server) handleCaller(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"from_program": s.fromProgram(r)})
}
