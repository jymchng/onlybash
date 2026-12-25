package api

import (
	"context"
	"net/http"

	"github.com/jymchng/onlybash/internal/runtime"
)

// AsideResult is the answer of POST /v1/sessions/{id}/aside.
type AsideResult struct {
	Text string `json:"text"`
	// Skipped is why the model was not asked: cold, plan, short, changed or
	// again.
	Skipped string `json:"skipped,omitempty"`
	// CostUSD is nil without a call, or a known price.
	CostUSD *float64 `json:"cost_usd,omitempty"`
}

func (s *Server) askAside(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	var in struct {
		Kind runtime.AsideKind `json:"kind"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if in.Kind != runtime.AsideSuggestion && in.Kind != runtime.AsideRecap {
		respondError(w, r, errBadRequest("kind must be suggestion or recap"))
		return
	}
	if s.Aside == nil {
		respondError(w, r, &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "not available on this server"})
		return
	}
	res, err := s.Aside(r.Context(), id, in.Kind)
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// AsideAsker asks the model something beside a conversation.
type AsideAsker func(ctx context.Context, sessionID string, kind runtime.AsideKind) (*AsideResult, error)
