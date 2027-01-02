package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// Rewind scopes.
const (
	RewindConversation = "conversation"
	RewindFiles        = "files"
	RewindBoth         = "both"
	RewindSummary      = "summary" // with undo: the messages a summary stands for
)

// RewindPrompt is one prompt a session can be rewound to.
type RewindPrompt struct {
	_               [0]func()
	N               int    `json:"n"`
	TaskID          string `json:"task_id,omitempty"`
	Text            string `json:"text"`
	Files           int    `json:"files"`
	Insertions      int    `json:"insertions"`
	Deletions       int    `json:"deletions"`
	CanRestoreFiles bool   `json:"can_restore_files"`
	// Unfinished: the turn was cut short before it was known what it changed,
	// as when the daemon was killed.
	Unfinished bool `json:"unfinished,omitempty"`
	// Reason is why files cannot be restored to before this prompt.
	Reason string `json:"reason,omitempty"`
	// Summarized: the prompt is among messages that a summary stands for now.
	Summarized bool `json:"summarized,omitempty"`
}

// RewindInfo is GET /v1/sessions/{id}/rewind. With ?whole=true the prompts are
// those of the whole conversation: the messages kept from before a summary
// stand in its place.
type RewindInfo struct {
	Prompts []RewindPrompt `json:"prompts"`
	// Entries is that conversation, for whole only.
	Entries []runtime.WholeEntry `json:"entries,omitempty"`
	CanUndo bool                 `json:"can_undo"`
	// FilesOff is why no file snapshots are taken for this session.
	FilesOff string `json:"files_off,omitempty"`
	// Summaries: POST /compact takes a part. UndoSummary: the last thing to
	// undo is such a summary, not a restore of files.
	Summaries   bool `json:"summaries,omitempty"`
	UndoSummary bool `json:"undo_summary,omitempty"`
}

// RewindRequest is the body of POST /v1/sessions/{id}/rewind.
type RewindRequest struct {
	_      [0]func()
	TaskID string `json:"task_id"`
	// Prompt is the number with ?whole=true of a prompt that has no task, for
	// the scope conversation.
	Prompt       int    `json:"prompt"`
	Scope        string `json:"scope"`
	DryRun       bool   `json:"dry_run"`
	OnConflict   string `json:"on_conflict"`
	ExpectedTree string `json:"expected_tree"`
	// Undo takes the last restore back instead, of files, or with the scope
	// summary the last summary of a part.
	Undo bool `json:"undo"`
}

// What a rewind did to the conversation.
const (
	ConversationUnchanged  = "unchanged"
	ConversationCut        = "cut"
	ConversationNewSession = "new_session" // nothing would be left: start a new one
	ConversationRestored   = "restored"    // the summarized messages are back
)

// RewindResult is the answer to it.
type RewindResult struct {
	Scope        string           `json:"scope"`
	Files        *snapshot.Result `json:"files,omitempty"`
	Conversation string           `json:"conversation"`
	// ConversationError: the files were restored, the transcript was not cut.
	ConversationError string `json:"conversation_error,omitempty"`
}

// Rewinder serves the rewind routes.
type Rewinder interface {
	RewindInfo(ctx context.Context, sessionID string, whole bool) (*RewindInfo, error)
	Rewind(ctx context.Context, sessionID string, req RewindRequest) (*RewindResult, error)
	// Diff is what one turn changed, or with taskID "" the whole session.
	Diff(ctx context.Context, sessionID, taskID string) (*SessionDiff, error)
	// ForgetSession drops a deleted session's snapshots; it runs before the
	// session's folder is removed.
	ForgetSession(ctx context.Context, sessionID string)
}

// SessionDiff is GET /v1/sessions/{id}/diff.
type SessionDiff struct {
	Patch string `json:"patch"` // as git writes it
	// Cut: the patch was too long, and its last files are missing.
	Cut bool `json:"cut,omitempty"`
	// Behind: what the turn that runs now changed is missing, since its files
	// could not be looked at in time.
	Behind bool `json:"behind,omitempty"`
	// Sizes has the bytes of the binary files, of which the patch says only
	// that they changed.
	Sizes map[string]int64 `json:"sizes,omitempty"`
	// Withheld are the files, or old names of them, that a Read rule of the
	// conversation keeps from being read without a question. The patch has them.
	Withheld []string `json:"withheld,omitempty"`
	// RulesAsked: Withheld is complete, also when it is empty.
	RulesAsked bool `json:"rules_asked,omitempty"`
	// Reason is why there is no patch.
	Reason string `json:"reason,omitempty"`
}

func (s *Server) getDiff(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	if s.rewinder == nil {
		respondError(w, r, &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "the changes of a session are not available on this server"})
		return
	}
	out, err := s.rewinder.Diff(r.Context(), id, r.URL.Query().Get("task_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// SetRewinder installs the rewind routes' handler.
func (s *Server) SetRewinder(r Rewinder) { s.rewinder = r }

func (s *Server) getRewind(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	if s.rewinder == nil {
		respondError(w, r, &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "rewind is not available on this server"})
		return
	}
	info, err := s.rewinder.RewindInfo(r.Context(), id, r.URL.Query().Get("whole") == "true")
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) postRewind(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	var in RewindRequest
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if in.Undo {
		if in.TaskID != "" || in.Scope != "" && in.Scope != RewindFiles && in.Scope != RewindSummary || in.Scope == RewindSummary && in.DryRun {
			respondError(w, r, errBadRequest("undo restores files, or a summary's messages, and takes no task_id"))
			return
		}
		if in.Scope == "" {
			in.Scope = RewindFiles
		}
	} else if in.TaskID == "" && (in.Prompt < 1 || in.Scope != RewindConversation) {
		respondError(w, r, errBadRequest("task_id is required"))
		return
	}
	switch in.Scope {
	case RewindConversation, RewindFiles, RewindBoth:
	case RewindSummary:
		if !in.Undo {
			respondError(w, r, errBadRequest("scope summary is for undo; POST /compact makes the summary"))
			return
		}
	default:
		respondError(w, r, errBadRequest("scope must be conversation, files or both"))
		return
	}
	switch in.OnConflict {
	case "", snapshot.OnConflictRefuse, snapshot.OnConflictSkip, snapshot.OnConflictForce:
	default:
		respondError(w, r, errBadRequest("on_conflict must be refuse, skip or force"))
		return
	}
	if s.rewinder == nil {
		respondError(w, r, &apiError{Status: http.StatusServiceUnavailable, Code: "unavailable", Message: "rewind is not available on this server"})
		return
	}
	res, err := s.rewinder.Rewind(r.Context(), id, in)
	if err != nil {
		respondRewindError(w, r, err)
		return
	}
	if !in.DryRun && (res.Conversation == ConversationCut || res.Conversation == ConversationRestored) {
		s.PublishNotification(Notification{Type: "session.changed", SessionID: id, State: "rewound", By: r.Header.Get(TerminalHeader)})
	}
	writeJSON(w, http.StatusOK, res)
}

func respondRewindError(w http.ResponseWriter, r *http.Request, err error) {
	var conflict *snapshot.ConflictError
	var none *snapshot.UnavailableError
	code := ""
	switch {
	case errors.As(err, &conflict):
		body := errorBody("rewind_conflict", err.Error())
		e := body["error"].(map[string]any)
		e["conflicts"], e["tree"] = conflict.Result.Conflicts, conflict.Result.Tree
		writeJSON(w, http.StatusConflict, body)
		return
	case errors.Is(err, runtime.ErrNoSummary):
		code = "conflict"
	case errors.Is(err, snapshot.ErrChanged):
		code = "rewind_conflict"
	case errors.Is(err, snapshot.ErrSessionBusy):
		code = "session_busy"
	case errors.Is(err, snapshot.ErrProjectBusy):
		code = "project_busy"
	case errors.As(err, &none):
		code = "files_unavailable"
	default:
		respondError(w, r, err)
		return
	}
	respondError(w, r, &apiError{Status: http.StatusConflict, Code: code, Message: err.Error()})
}
