package web

import (
	"log/slog"
	"net/http"
	"slices"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// Going back to before an earlier message: the conversation is cut there, the
// project's files are put back, or both. It is the daemon's rewind, with what
// the browser may ask of it kept small: never over a file that something else
// changed, and nothing before a dry run and a second yes.

const maxPaths = 200 // that are named

type earlier struct {
	TaskID     string `json:"task_id"`
	Text       string `json:"text"`
	Files      int    `json:"files"`
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
	CanFiles   bool   `json:"can_restore_files"`
	Reason     string `json:"reason,omitempty"`
}

// rewindable is GET /web/sessions/{id}/rewind.
func (s *Server) rewindable(w http.ResponseWriter, r *http.Request) error {
	sess, tasks, err := s.conversation(r)
	if err != nil {
		return err
	}
	out := struct {
		Prompts  []earlier `json:"prompts"` // oldest first
		FilesOff string    `json:"files_off,omitempty"`
		CanUndo  bool      `json:"can_undo,omitempty"`
		Cannot   string    `json:"cannot,omitempty"`
	}{Prompts: []earlier{}}
	if _, out.Cannot = maySend(sess, tasks); out.Cannot != "" {
		answer(w, http.StatusOK, out)
		return nil
	}
	info, err := s.api.RewindInfo(r.Context(), sess.ID)
	if err != nil {
		return err
	}
	for _, p := range info.Prompts {
		if p.TaskID != "" { // others were said during a turn
			out.Prompts = append(out.Prompts, earlier{TaskID: p.TaskID, Text: p.Text, Files: p.Files, Insertions: p.Insertions, Deletions: p.Deletions,
				CanFiles: p.CanRestoreFiles, Reason: visible(p.Reason)})
		}
	}
	out.FilesOff, out.CanUndo = visible(info.FilesOff), info.CanUndo && !info.UndoSummary
	answer(w, http.StatusOK, out)
	return nil
}

type pathWhy struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// rewound is what a rewind did, or would do.
type rewound struct {
	Scope        string    `json:"scope"`
	Conversation string    `json:"conversation"` // unchanged, cut, or new_session: nothing would be left
	Problem      string    `json:"problem,omitempty"`
	Restored     []string  `json:"restored"`
	Deleted      []string  `json:"deleted"`
	Kept         []pathWhy `json:"kept"` // something else changed them, or they cannot be put back
	Failed       []pathWhy `json:"failed"`
	More         int       `json:"more,omitempty"` // files that are not named
	Tree         string    `json:"tree,omitempty"`
	Input        string    `json:"input,omitempty"` // the message, to write it anew
}

// rewind is POST /web/sessions/{id}/rewind.
func (s *Server) rewind(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		TaskID    string `json:"task_id"`
		Scope     string `json:"scope"`
		Undo      bool   `json:"undo"` // takes the last restore of files back
		DryRun    bool   `json:"dry_run"`
		Tree      string `json:"tree"` // the dry run's
		Confirmed bool   `json:"confirmed"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	files := in.Undo || in.Scope == "files" || in.Scope == "both"
	switch {
	case in.Undo && in.TaskID == "" && in.Scope == "":
	case !in.Undo && validID(in.TaskID) && (files || in.Scope == "conversation"):
	default:
		return refuse(http.StatusBadRequest, "invalid_request", "Going back needs a message and what is to go back: the conversation, the files or both.")
	}
	if !in.DryRun && !in.Confirmed {
		return refuse(http.StatusConflict, "confirm_required", "Going back needs a second yes.")
	}
	if !in.DryRun && files && in.Tree == "" {
		return refuse(http.StatusConflict, "look_first", "Look first at which files would change.")
	}
	sess, tasks, err := s.conversation(r)
	if err != nil {
		return err
	}
	if _, why := maySend(sess, tasks); why != "" {
		return refuse(http.StatusForbidden, "not_from_browser", why)
	}
	input := ""
	if !in.Undo {
		i := slices.IndexFunc(tasks, func(t *core.Task) bool { return t.ID == in.TaskID })
		if i < 0 {
			return refuse(http.StatusNotFound, "not_found", "This message is not in the conversation any more.")
		}
		input = tasks[i].Input
	}
	req := client.RewindRequest{TaskID: in.TaskID, Scope: in.Scope, DryRun: in.DryRun, Undo: in.Undo, ExpectedTree: in.Tree}
	if files {
		req.OnConflict = snapshot.OnConflictSkip
	}
	if in.Undo {
		req.Scope = "files"
	}
	res, err := s.api.Rewind(r.Context(), sess.ID, req)
	if err != nil {
		return err
	}
	out := viewRewind(res)
	if !in.DryRun {
		slog.Info("web: went back", "device", deviceOf(r).ID, "name", deviceOf(r).Name, "session_id", sess.ID, "task_id", in.TaskID, "scope", req.Scope, "undo", in.Undo)
	}
	if out.Conversation == "cut" {
		out.Input = input
	}
	answer(w, http.StatusOK, out)
	return nil
}

func viewRewind(res *client.RewindResult) rewound {
	out := rewound{Scope: res.Scope, Conversation: res.Conversation, Problem: visible(res.ConversationError), Restored: []string{}, Deleted: []string{}, Kept: []pathWhy{}, Failed: []pathWhy{}}
	f := res.Files
	if f == nil {
		return out
	}
	out.Tree = f.Tree
	left := maxPaths
	room := func(n int) int {
		take := min(n, left)
		left -= take
		out.More += n - take
		return take
	}
	names := func(all []string) []string {
		some := []string{}
		for _, p := range all[:room(len(all))] {
			some = append(some, visible(p))
		}
		return some
	}
	whys := func(all []snapshot.PathReason) []pathWhy {
		some := []pathWhy{}
		for _, p := range all[:room(len(all))] {
			some = append(some, pathWhy{visible(p.Path), p.Reason})
		}
		return some
	}
	out.Failed = whys(f.Failed)
	out.Kept = whys(f.Skipped)
	out.Restored, out.Deleted = names(f.Restored), names(f.Deleted)
	return out
}
