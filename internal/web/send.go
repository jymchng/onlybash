package web

import (
	"context"
	"net/http"
	"sync"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/server"
)

const maxMessage = 100_000 // characters

type sent struct {
	TaskID string `json:"task_id"`
	Queued bool   `json:"queued"`
}

// sending remembers what was sent, so that a browser that got no answer can
// ask again without sending twice.
type sending struct {
	mu    sync.Mutex
	done  map[string]*once
	order []string
}

type once struct {
	mu  sync.Mutex
	out *sent
}

func (s *sending) of(key string) *once {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o := s.done[key]; o != nil {
		return o
	}
	if s.done == nil {
		s.done = map[string]*once{}
	}
	if len(s.order) >= 1000 {
		delete(s.done, s.order[0])
		s.order = s.order[1:]
	}
	o := &once{}
	s.done[key], s.order = o, append(s.order, key)
	return o
}

// send is POST /web/sessions/{id}/send.
func (s *Server) send(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Text string `json:"text"`
		ID   string `json:"id"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if plain(in.Text) == "" || !validID(in.ID) || len(in.ID) < 8 || len(in.ID) > 64 {
		return refuse(http.StatusBadRequest, "invalid_request", "A message needs a text, and an id of 8 to 64 letters, digits, - and _.")
	}
	if utf8.RuneCountInString(in.Text) > maxMessage {
		return refuse(http.StatusRequestEntityTooLarge, "too_large", "The message is longer than 100,000 characters.")
	}
	session := r.PathValue("id")
	o := s.sending.of(deviceOf(r).ID + "/" + session + "/" + in.ID)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.out == nil {
		out, err := s.sendOnce(r.Context(), session, deviceOf(r).ID, in.ID, in.Text)
		if err != nil {
			return err
		}
		o.out = out
	}
	answer(w, http.StatusAccepted, o.out)
	return nil
}

// sendOnce gives the running turn the browser's own id, by which the page knows
// its message again in the event "user.message".
func (s *Server) sendOnce(ctx context.Context, session, device, id, text string) (*sent, error) {
	sess, err := s.api.GetSession(ctx, session)
	if err != nil {
		return nil, err
	}
	tasks, err := s.turns(ctx, session)
	if err != nil {
		return nil, err
	}
	mode, why := maySend(sess, tasks)
	if why != "" {
		return nil, refuse(http.StatusForbidden, "not_from_browser", why)
	}
	for i := len(tasks) - 1; i >= 0; i-- {
		if t := tasks[i]; !t.State.Terminal() {
			if ok, err := s.api.PostMessage(ctx, session, t.ID, id, text); err != nil {
				return nil, err
			} else if ok {
				return &sent{TaskID: t.ID, Queued: true}, nil
			}
		}
	}
	agent, exec, meta, _ := server.BrowserTurn(tasks)
	exec.PermissionMode = mode // the one that was looked at, whatever it becomes meanwhile
	ref, err := s.api.SubmitTask(ctx, agent, client.TaskSubmit{Input: text, SessionID: session, Execution: &exec, Metadata: meta}, "web_"+device+"_"+id)
	if err != nil {
		return nil, err
	}
	return &sent{TaskID: ref.TaskID}, nil
}

// turns are the conversation's turns, oldest first.
func (s *Server) turns(ctx context.Context, session string) ([]*core.Task, error) {
	return s.api.ListTasks(ctx, map[string]string{"session_id": session, "roots": "true"})
}

// maySend says why a conversation takes no messages from a browser, "" when it
// does, and the permission mode it is in.
func maySend(sess *core.Session, tasks []*core.Task) (mode core.PermissionMode, why string) {
	if sess.Remote != nil {
		return "", "This conversation runs on another computer. Send to it from a terminal."
	}
	_, exec, _, ok := server.BrowserTurn(tasks)
	if !ok {
		return "", "This conversation has no turn that a message could go on from. Send to it from a terminal."
	}
	mode = sess.PermissionMode
	if mode == "" {
		mode = exec.PermissionMode
	}
	switch mode {
	case core.PermBypass:
		return "", "This conversation runs without permission checks (bypassPermissions), so it takes messages from the terminal only. You can read it, stop it and answer it here."
	case "":
		return "", "The permission mode of this conversation is not known. Send to it from a terminal first."
	}
	return mode, ""
}
