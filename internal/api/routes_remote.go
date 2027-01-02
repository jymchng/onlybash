package api

import (
	"context"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
)

// APIVersion is the integer GET /v1/runtime/info reports, so another
// OnlyBash host can tell whether it speaks a compatible API (PRD-011).
const APIVersion = 1

// Capabilities are what GET /v1/runtime/info says this server offers.
var Capabilities = []string{"sessions", "spawn", "events.stream", "messages", "notices", "bundles", "messages.back", CapabilityMessagesOnce, CapabilityMessagesTurn, CapabilitySettings, CapabilityAgents, CapabilityMainAgent, CapabilityRestricted}

// CapabilitySettings says the server reads --settings from a task (metadata
// "settings"); an older one would run without it.
const CapabilitySettings = "settings"

// CapabilityMessagesOnce says that a message to a running turn which is sent
// again with the same id counts once, also after that turn has ended.
const CapabilityMessagesOnce = "messages.once"

// CapabilityMessagesTurn says that the server tells which turn read a message:
// GET /v1/sessions/{id}/messages/{message_id}.
const CapabilityMessagesTurn = "messages.turn"

// CapabilityHandover says that a daemon asked to make way takes prompts until it
// goes. One up to v0.8.207 refuses them for as long as a turn runs, also one
// that waits for an answer: such a daemon is not asked while it works.
const CapabilityHandover = "handover.open"

// CapabilityAgents says the same of --agents (metadata "agents").
const CapabilityAgents = "agents"

// CapabilityRestricted says the server holds a session to --restricted; an older
// one would run it with every tool.
const CapabilityRestricted = "restricted"

// CapabilityMainAgent says that a conversation can run as an agent of a file.
const CapabilityMainAgent = "main_agent"

// maxBundleBytes caps POST /v1/remote/bundles (PRD-012).
const maxBundleBytes = 200 << 20

// RemoteHosts serves the remote-host routes: the hosts this daemon may
// reach (PRD-011), the proxy to them (PRD-015), and the endpoints another
// host calls to start a session here (PRD-012).
type RemoteHosts interface {
	// Hosts lists the configured hosts, no secrets; with check each one's
	// status too.
	Hosts(ctx context.Context, check bool) any
	// Proxy forwards r to host's API at path (which starts with /v1/).
	Proxy(w http.ResponseWriter, r *http.Request, host, path string)
	// AcceptSpawn starts a session here for another host.
	AcceptSpawn(ctx context.Context, body []byte, idempotencyKey string) (any, error)
	// AcceptBundle stores a git bundle and returns its id.
	AcceptBundle(ctx context.Context, body io.Reader) (string, error)
	// DeleteOnHost deletes a mirrored session on its host as well.
	DeleteOnHost(ctx context.Context, mirrorID string) error
}

// SetRemoteHosts installs the remote-host routes' collaborator.
func (s *Server) SetRemoteHosts(r RemoteHosts) { s.remote = r }

// NewError is an API error with an HTTP status, for collaborators that
// answer through these routes.
//
//go:noinline
func NewError(status int, code, msg string) error {
	return &apiError{Status: status, Code: code, Message: msg}
}

func (s *Server) mountRemoteRoutes(r chi.Router) {
	r.Get("/remote/hosts", func(w http.ResponseWriter, r *http.Request) {
		if s.remote == nil {
			writeJSON(w, http.StatusOK, map[string]any{"hosts": []any{}})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"hosts": s.remote.Hosts(r.Context(), r.URL.Query().Get("check") != "false")})
	})
	s.mountReceived(r)
	r.HandleFunc("/remote/hosts/{host}/*", func(w http.ResponseWriter, r *http.Request) {
		if s.remote == nil {
			respondError(w, r, errNotFound("remote host"))
			return
		}
		if s.fromProgram(r) { // that computer cannot see who sent it
			if forPerson(strings.TrimPrefix(path.Clean("/"+chi.URLParam(r, "*")), "/v1/")) {
				respondError(w, r, s.onlyThePerson(r))
				return
			}
			said := "1"
			if mode, err := s.speaksAtMost(r); err == nil && mode != "" {
				said = string(mode)
			}
			calls.SetHeader(r.Header, core.ProgramHeader, said)
		}
		s.remote.Proxy(w, r, chi.URLParam(r, "host"), "/"+chi.URLParam(r, "*"))
	})
	r.Post("/remote/spawn", func(w http.ResponseWriter, r *http.Request) {
		if s.remote == nil {
			respondError(w, r, NewError(http.StatusForbidden, "spawn_refused", "this server does not accept spawned sessions"))
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			respondError(w, r, errBadRequest("read body: "+err.Error()))
			return
		}
		mode, err := s.speaksAtMost(r)
		if err != nil {
			respondError(w, r, err)
			return
		}
		ctx := context.WithValue(r.Context(), spokenKey{}, mode)
		if s.fromProgram(r) {
			ctx = context.WithValue(ctx, programKey{}, s.conversationOf(r))
		}
		out, err := s.remote.AcceptSpawn(ctx, body, r.Header.Get("Idempotency-Key"))
		if err != nil {
			respondError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, out)
	})
	r.Post("/remote/bundles", func(w http.ResponseWriter, r *http.Request) {
		if s.remote == nil {
			respondError(w, r, NewError(http.StatusForbidden, "spawn_refused", "this server does not accept bundles"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxBundleBytes)
		id, err := s.remote.AcceptBundle(r.Context(), r.Body)
		if err != nil {
			respondError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"bundle_id": id})
	})
}
