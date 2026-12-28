package api

import (
	"net/http"
	"path/filepath"
	"strings"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// ShellOutputPost is the POST /v1/sessions/{session_id}/shell-output body: a
// "!" command with its output, as the model reads it.
type ShellOutputPost struct {
	Text string `json:"text"`
}

// keepShellOutput puts into a conversation what a person ran beside it and
// leaves behind there. Nothing answers it: the model reads it with the next
// prompt, or now when a turn runs.
func (s *Server) keepShellOutput(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	var in ShellOutputPost
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		respondError(w, r, errBadRequest("text is required"))
		return
	}
	s.shellOutput.Lock() // two at once would each write the file without the other
	defer s.shellOutput.Unlock()
	tasks, err := s.deps.Store.ListTasks(r.Context(), store.TaskFilter{SessionID: id})
	if err != nil {
		respondError(w, r, err)
		return
	}
	for _, t := range tasks {
		if t.ParentTaskID != "" || t.State.Terminal() {
			continue
		}
		// The turn owns the transcript, and reads its inbox.
		if s.shells == nil || !s.shells.PostUserMessage(id, runtime.UserMessage{ID: core.NewID("msg_"), Text: in.Text, NotTyped: true, Shell: true, Keep: true}) {
			respondError(w, r, errConflict("a turn is starting or ending in this session; try again"))
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
		return
	}
	dir, err := s.transcriptDir(id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	tr, err := s.deps.Unsaved.Open(filepath.Join(dir, "transcript.json"))
	if err == nil {
		tr.Append(runtime.TranscriptEntry{Role: model.RoleUser, Content: in.Text, Timestamp: core.Now()})
		err = tr.Save()
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "kept"})
}
