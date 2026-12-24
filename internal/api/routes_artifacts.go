package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/core"
)

// artifactCreate is the body for POST /v1/artifacts.
type artifactCreate struct {
	_           [0]func()
	URI         string `json:"uri"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Checksum    string `json:"checksum"`
	TaskID      string `json:"task_id"`
	SessionID   string `json:"session_id"`
}

func (s *Server) mountArtifactRoutes(r chi.Router) {
	r.Post("/artifacts", s.createArtifact)
	r.Get("/artifacts/{artifact_id}", s.getArtifact)
}

func (s *Server) createArtifact(w http.ResponseWriter, r *http.Request) {
	var in artifactCreate
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if in.URI == "" {
		respondError(w, r, errBadRequest("uri is required"))
		return
	}
	if in.SizeBytes < 0 {
		respondError(w, r, errBadRequest("size_bytes must not be negative"))
		return
	}
	art := &core.Artifact{
		ID:          core.NewID(core.PrefixArtifact),
		URI:         in.URI,
		ContentType: firstNonEmpty(in.ContentType, "application/octet-stream"),
		SizeBytes:   in.SizeBytes,
		Checksum:    in.Checksum,
		TaskID:      in.TaskID,
		SessionID:   in.SessionID,
		CreatedAt:   core.Now(),
	}
	if err := s.deps.Store.PutArtifact(r.Context(), art); err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, art)
}

func (s *Server) getArtifact(w http.ResponseWriter, r *http.Request) {
	art, err := s.deps.Store.GetArtifact(r.Context(), pathID(r, "artifact_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, art)
}
