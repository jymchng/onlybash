package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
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
	// SessionID is a new conversation's.
	SessionID string `json:"session_id,omitempty"`
}

// sending remembers what was sent, so that a browser that got no answer can
// ask again without sending twice.
type sending struct {
	mu    sync.Mutex
	done  map[string]*once
	order []string
}

type once struct {
	mu    sync.Mutex
	out   *sent
	about string // what was sent, hashed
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
		// Again says that it was sent before and the answer did not come. This
		// server may not know of it: it can be another than the one then.
		Again bool `json:"again"`
		// Pictures are names that this device got from POST /web/pictures.
		Pictures []string `json:"pictures"`
		// Effort is for a turn that this message begins.
		Effort string `json:"effort"`
		// Mentions are the words after @ that a person typed or chose, not
		// those of a text that was pasted.
		Mentions []string `json:"mentions"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if plain(in.Text) == "" && len(in.Pictures) == 0 || !validID(in.ID) || len(in.ID) < 8 || len(in.ID) > 64 {
		return refuse(http.StatusBadRequest, "invalid_request", "A message needs a text, and an id of 8 to 64 letters, digits, - and _.")
	}
	if utf8.RuneCountInString(in.Text) > maxMessage {
		return refuse(http.StatusRequestEntityTooLarge, "too_large", "The message is longer than 100,000 characters.")
	}
	if len(in.Pictures) > maxPictures {
		return refuse(http.StatusBadRequest, "invalid_request", "At most 10 pictures go with one message.")
	}
	if len(in.Mentions) > core.MaxFileMentions {
		return refuse(http.StatusBadRequest, "invalid_request", "At most 100 files can be named in one message.")
	}
	session := r.PathValue("id")
	o := s.sending.of(deviceOf(r).ID + "/" + session + "/" + in.ID)
	o.mu.Lock()
	defer o.mu.Unlock()
	about := hashed(strings.Join(in.Pictures, "\n") + "\x00" + in.Text)
	if o.out != nil && o.about != about {
		return refuse(http.StatusConflict, "conflict", "Something else was sent with this id.")
	}
	if o.out == nil {
		out, err := s.sendOnce(r.Context(), session, deviceOf(r).ID, in.ID, in.Text, in.Effort, in.Pictures, mentioned(in.Text, in.Mentions), in.Again)
		if err != nil {
			return err
		}
		o.out, o.about = out, about
	}
	answer(w, http.StatusAccepted, o.out)
	return nil
}

// sendOnce gives the running turn the browser's own id, by which the page knows
// its message again in the event "user.message".
func (s *Server) sendOnce(ctx context.Context, session, device, id, text, effort string, pictures, files []string, again bool) (*sent, error) {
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
	key := "web_" + device + "_" + id
	if i := slices.IndexFunc(tasks, func(t *core.Task) bool { return t.IdempotencyKey == key }); i >= 0 {
		want := text
		if len(pictures) > 0 {
			want = withPictures(text, len(pictures))
		}
		if tasks[i].Input != want {
			return nil, refuse(http.StatusConflict, "conflict", "Something else was sent with this id.")
		}
		if names := tasks[i].Metadata[core.MetaPastedImages]; names != "" {
			s.pictures.forget(strings.Split(names, "\n"))
		}
		return &sent{TaskID: tasks[i].ID}, nil // the turn that it started
	}
	// Before the turns that run: one that began since does not know the message.
	if again {
		if t, err := s.reader(ctx, tasks, id); err != nil {
			return nil, err
		} else if t != "" {
			return &sent{TaskID: t, Queued: true}, nil
		}
	}
	for i := len(tasks) - 1; i >= 0; i-- {
		if t := tasks[i]; !t.State.Terminal() {
			if len(pictures) > 0 { // what a running turn is told is text
				return nil, refuse(http.StatusConflict, "turn_runs", "Pictures go with a new turn. Send them when this one is over.")
			}
			if ok, err := s.api.PostTyped(ctx, session, t.ID, id, text, files, nil); err != nil {
				return nil, err
			} else if ok {
				return &sent{TaskID: t.ID, Queued: true}, nil
			}
		}
	}
	agent, exec, meta, _ := server.BrowserTurn(tasks)
	if err := withEffort(meta, effort, func() string {
		_, name := s.api.ConversationModel(ctx, session, agent)
		return name
	}); err != nil {
		return nil, err
	}
	exec.PermissionMode = mode // the one that was looked at, whatever it becomes meanwhile
	if len(files) > 0 {
		meta[core.MetaFileMentions] = strings.Join(files, "\n")
	}
	taken := func() {}
	if len(pictures) > 0 {
		if err := s.blind(ctx, session, agent); err != nil {
			return nil, err
		}
		back, done, ok := s.pictures.take(device, pictures)
		if !ok {
			return nil, refuse(http.StatusConflict, "picture_gone", "A picture is not here any more. Add it again.")
		}
		defer func() {
			if err != nil {
				back()
			}
		}()
		text, taken = withPictures(text, len(pictures)), done
		meta[core.MetaPastedImages] = strings.Join(pictures, "\n")
	}
	ref, err := s.api.SubmitTask(ctx, agent, client.TaskSubmit{Input: text, SessionID: session, Execution: &exec, Metadata: meta}, key)
	if err != nil {
		return nil, err
	}
	taken()
	return &sent{TaskID: ref.TaskID}, nil
}

// reader is the turn that has read the message id, by its events, "" for none:
// one of the last that ran, as a page does not ask long after.
func (s *Server) reader(ctx context.Context, tasks []*core.Task, id string) (string, error) {
	for i := len(tasks) - 1; i >= 0 && i >= len(tasks)-20; i-- {
		events, err := s.api.Events(ctx, tasks[i].ID, 0)
		if err != nil {
			return "", err
		}
		for _, e := range events {
			if e.Type != "user.message" {
				continue
			}
			if ids, _ := e.Data["ids"].([]any); slices.Contains(ids, any(id)) {
				return tasks[i].ID, nil
			}
		}
	}
	return "", nil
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
