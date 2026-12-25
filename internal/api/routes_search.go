package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/pullrequest"
	"github.com/jymchng/onlybash/internal/runtime"
)

// searchProgress is how often a search says how far it is.
const searchProgress = 100 * time.Millisecond

// searchSessions is POST /v1/sessions/search: it reads the transcripts of
// the named sessions in that order and sends the first line of each that has
// the query, one JSON object per line, as they are found (PRD-077). It ends
// when the client goes away.
func (s *Server) searchSessions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query      string   `json:"query"`
		SessionIDs []string `json:"session_ids"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if strings.TrimSpace(in.Query) == "" {
		respondError(w, r, errBadRequest("query is required"))
		return
	}
	for _, id := range in.SessionIDs {
		if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\\x00") {
			respondError(w, r, errBadRequest("session_ids holds an invalid id"))
			return
		}
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		respondError(w, r, errBadRequest("streaming unsupported by this server"))
		return
	}
	calls.SetHeader(w.Header(), "Content-Type", "application/x-ndjson")
	calls.SetHeader(w.Header(), "Cache-Control", "no-cache")
	calls.SetHeader(w.Header(), "X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	send := func(l core.SearchLine) bool {
		if enc.Encode(l) != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	ctx := r.Context()
	search := runtime.NewTranscriptSearch(in.Query)
	pr, _ := pullrequest.Parse(in.Query)
	told := time.Now()
	for i, id := range in.SessionIDs {
		line := core.SearchLine{SessionID: id}
		dir, err := s.transcriptDir(id)
		m := s.linkedTo(ctx, pr, id)
		if err == nil && m == nil {
			m, err = search.File(ctx, filepath.Join(dir, "transcript.json"))
		}
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, fs.ErrNotExist):
			line.Problem = core.SearchMissing
		case err != nil:
			line.Problem = core.SearchUnreadable
		case m != nil:
			line.Role, line.Text = m.Role, m.Text
		}
		if (m != nil || err != nil) && !send(line) {
			return
		}
		if time.Since(told) >= searchProgress {
			told = time.Now()
			if !send(core.SearchLine{Searched: i + 1}) {
				return
			}
		}
	}
	send(core.SearchLine{Done: true, Searched: len(in.SessionIDs), Bytes: search.Bytes})
}

// linkedTo finds a conversation by the address of a pull request it worked on.
func (s *Server) linkedTo(ctx context.Context, pr pullrequest.Ref, id string) *runtime.TranscriptMatch {
	if pr.URL == "" || s.deps.Store == nil {
		return nil
	}
	sess, err := s.deps.Store.GetSession(ctx, id)
	if err != nil || !slices.ContainsFunc(sess.PullRequests, pr.Names) {
		return nil
	}
	return &runtime.TranscriptMatch{Role: "assistant", Text: pr.URL}
}
