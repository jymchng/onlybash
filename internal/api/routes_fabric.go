package api

import (
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/core"
)

func (s *Server) mountFabricRoutes(r chi.Router) {
	r.Get("/fabric/sessions", s.fabricSessions)
	r.Post("/fabric/messages", s.fabricSend)
}

func (s *Server) fabricSessions(w http.ResponseWriter, r *http.Request) {
	if s.deps.Fabric == nil {
		list(w, "sessions", []any{})
		return
	}
	sessions, err := s.deps.Fabric.Registry().List(r.Context())
	if err != nil {
		respondError(w, r, err)
		return
	}
	out := make([]fabricSession, 0, len(sessions))
	for _, sess := range sessions {
		fs := fabricSession{Session: sess}
		if s.consuming != nil {
			fs.Consuming = s.consuming(sess.ID)
		}
		out = append(out, fs)
	}
	list(w, "sessions", out)
}

// fabricSession is a registered session and whether this server consumes
// its inbox (PRD-014). machine_id is the session's own field.
type fabricSession struct {
	*core.Session
	Consuming bool `json:"consuming"`
}

// programsMessages are the types of message that a program of an agent may send:
// what it could ask for over the API as well. All others tell of something that
// happened, and the daemon of the computer where it did sends them.
var programsMessages = []core.MessageType{core.MsgHealthPing, core.MsgTaskSubmit, core.MsgTaskCancel, core.MsgSessionClose,
	core.MsgDelegationRequest, core.MsgDelegationCancel}

func (s *Server) fabricSend(w http.ResponseWriter, r *http.Request) {
	if s.deps.Fabric == nil {
		respondError(w, r, errConflict("fabric is not configured"))
		return
	}
	var m core.Message
	if err := decodeJSON(w, r, &m); err != nil {
		respondError(w, r, err)
		return
	}
	if m.ProtocolVersion == "" {
		m.ProtocolVersion = core.ProtocolVersion
	}
	if m.MessageID == "" {
		m.MessageID = core.NewID(core.PrefixMessage)
	}
	if m.Timestamp.IsZero() {
		m.Timestamp = core.Now()
	}
	// The server signs for the caller it authenticated (PRD-014): a
	// client's own auth, machine or principal is never passed on.
	m.Auth = nil
	m.Source.MachineID = s.deps.Fabric.MachineID()
	m.Source.Principal = "local"
	if s.deps.Config != nil && s.deps.Config.APIToken != "" {
		m.Source.Principal = "api-token"
	}
	if s.fromProgram(r) {
		if !slices.Contains(programsMessages, m.Type) {
			respondError(w, r, NewError(http.StatusForbidden, "not_sent", "a program that an agent started cannot send "+string(m.Type)+": only the daemon of a computer does"))
			return
		}
		// What comes back goes to the one that asks, not to another conversation.
		if m.Source.SessionID = s.conversationOf(r); m.Source.SessionID == "" && m.Source.AgentID == "" {
			m.Source.AgentID = "program"
		}
		if origin, ok := m.Payload["origin"].(map[string]any); ok {
			origin["session_id"] = m.Source.SessionID
			delete(origin, "task_id")
		} else {
			delete(m.Payload, "origin")
		}
	}
	mode, err := s.speaksAtMost(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if mode != "" && m.Payload == nil {
		m.Payload = map[string]any{}
	}
	switch {
	case mode == "":
	case m.Type == core.MsgTaskSubmit:
		m.Payload["mode"] = string(mode) // the turn there gets no looser one
	case m.Type == core.MsgDelegationRequest:
		// Nor does the conversation there, which cannot know who began it.
		said, _ := m.Payload["permission_mode"].(string)
		want, ok := core.ParsePermissionMode(said)
		if !ok || want == "" {
			want = core.PermAuto
		}
		m.Payload["permission_mode"] = string(core.NarrowPermissionMode(want, mode))
	}
	if err := m.Validate(); err != nil {
		respondError(w, r, errUnprocessable(err.Error()))
		return
	}
	if err := s.deps.Fabric.Send(r.Context(), &m); err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"message_id": m.MessageID})
}
