package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/server"
)

// A browser begins a conversation only where the person allowed it in the
// settings, and only in a folder where they had one in a terminal and which
// they trust. It names that conversation, never a folder.

const (
	maxFolders    = 30
	folderPages   = 5 // of 200 conversations that are looked through
	sessionAppear = 10 * time.Second
)

// place is a folder where a conversation can begin.
type place struct {
	Like   string   `json:"like"` // a conversation of the person there
	Folder string   `json:"folder"`
	Mode   string   `json:"mode"`
	Left   []string `json:"left,omitempty"` // flags of that conversation that the new one has not

	dir   string // with its links followed
	agent string
	exec  core.ExecutionConfig
}

func (s *Server) mayStart() error {
	if s.o.MayStart == nil {
		return errors.New("it is off")
	}
	return s.o.MayStart()
}

// placeOf is where the conversation sess was, as things are now.
func (s *Server) placeOf(ctx context.Context, session string) (*place, error) {
	sess, err := s.api.GetSession(ctx, session)
	if err != nil {
		return nil, err
	}
	no := func(why string) error {
		return refuse(http.StatusForbidden, "folder", "No conversation can begin there from a browser: "+visible(why)+".")
	}
	if sess.Remote != nil || sess.SpawnedBy != nil {
		return nil, no("you did not begin this one on this computer")
	}
	tasks, err := s.turns(ctx, session)
	if err != nil {
		return nil, err
	}
	last := server.PersonsTurn(tasks)
	if last == nil || !filepath.IsAbs(last.Metadata[server.ProjectDirKey]) {
		return nil, no("you had no conversation there in a terminal")
	}
	dir, err := filepath.EvalSymlinks(last.Metadata[server.ProjectDirKey])
	if err != nil {
		return nil, no("the folder is not there")
	}
	if err := config.WebFolderRefused(dir); err != nil {
		return nil, no(err.Error())
	}
	ag, err := s.api.GetAgent(ctx, last.AgentID)
	if err != nil {
		return nil, err
	}
	if ag.Labels["auto"] != "true" || ag.Labels["auto_kind"] != "cli" { // not a terminal's own; it may have a sandbox or a policy
		return nil, no("your conversation there ran as an agent of the server")
	}
	rules, err := config.ReadTaskPermissions(dir, nil)
	if err != nil {
		return nil, no("its settings cannot be read")
	}
	mode := core.PermManual // or what is narrower and what a terminal begins with there
	if m, ok := core.ParsePermissionMode(rules.DefaultMode); ok && (m == core.PermPlan || m == core.PermDontAsk) {
		mode = m
	}
	return &place{Like: session, Folder: visible(dir), Mode: string(mode), Left: server.NewFlags(last), dir: dir, agent: ag.ID, exec: ag.Execution}, nil
}

// folders is GET /web/folders.
func (s *Server) folders(w http.ResponseWriter, r *http.Request) error {
	if err := s.mayStart(); err != nil {
		answer(w, http.StatusOK, map[string]any{"folders": []*place{}, "off": err.Error()})
		return nil
	}
	out, tried, after := []*place{}, map[string]int{}, ""
	for range folderPages {
		var in struct {
			Tasks []*core.Task `json:"tasks"`
			Next  string       `json:"next_cursor"`
		}
		q := map[string]string{"slim": "true", "limit": "200", "roots": "true", "latest_per_session": "true", "order": "desc"}
		if after != "" {
			q["after"] = after
		}
		if err := s.api.Page(r.Context(), "/v1/tasks", q, &in); err != nil {
			return err
		}
		for _, t := range in.Tasks {
			dir := t.Metadata[server.ProjectDirKey]
			if t.SessionID == "" || dir == "" || tried[dir] < 0 || tried[dir] >= 10 || len(out) >= maxFolders {
				continue // the folder is there, or ten of its conversations were no help
			}
			tried[dir]++
			p, err := s.placeOf(r.Context(), t.SessionID)
			var no *problem
			var gone *client.APIError
			if errors.As(err, &no) || errors.As(err, &gone) && gone.Status == http.StatusNotFound {
				continue
			} else if err != nil {
				return err
			}
			tried[dir] = -1
			if !hasPlace(out, p.dir) {
				out = append(out, p)
			}
		}
		if after = in.Next; after == "" || len(out) >= maxFolders {
			break
		}
	}
	answer(w, http.StatusOK, map[string]any{"folders": out})
	return nil
}

func hasPlace(all []*place, dir string) bool {
	for _, p := range all {
		if p.dir == dir {
			return true
		}
	}
	return false
}

// begin is POST /web/conversations. All is looked at again: the list may be
// old, and a browser can send what it likes.
func (s *Server) begin(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Like string `json:"like"`
		Text string `json:"text"`
		ID   string `json:"id"` // of this try, so that it begins once
		// Mentions are as in send.
		Mentions []string `json:"mentions"`
		// Model and Effort are what it begins with, "" for what the folder has.
		Model  string `json:"model"`
		Effort string `json:"effort"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if !validID(in.Like) || plain(in.Text) == "" || !validID(in.ID) || len(in.ID) < 8 || len(in.ID) > 64 {
		return refuse(http.StatusBadRequest, "invalid_request", "A conversation needs a folder, a text, and an id of 8 to 64 letters, digits, - and _.")
	}
	if utf8.RuneCountInString(in.Text) > maxMessage {
		return refuse(http.StatusRequestEntityTooLarge, "too_large", "The message is longer than 100,000 characters.")
	}
	if len(in.Mentions) > core.MaxFileMentions {
		return refuse(http.StatusBadRequest, "invalid_request", "At most 100 files can be named in one message.")
	}
	device := deviceOf(r)
	key, about := "web_new_"+device.ID+"_"+in.ID, hashed(in.Like+"\n"+in.Text+"\n"+in.Model+"\n"+in.Effort)
	other := refuse(http.StatusConflict, "conflict", "Something else was sent with this id.")
	o := s.sending.of(key)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.about != "" && o.about != about {
		return other
	}
	if o.out == nil {
		if err := s.mayStart(); err != nil {
			return refuse(http.StatusForbidden, "off", "Conversations cannot begin from a browser: "+visible(err.Error())+".")
		}
		p, err := s.placeOf(r.Context(), in.Like)
		if err != nil {
			return err
		}
		if wait := s.begins.allow(device.ID); wait > 0 {
			return slowDown(wait)
		}
		exec, meta := server.NewTurn(p.dir, core.PermissionMode(p.Mode), p.exec)
		if off, _ := envvar.First(envvar.DisableTerminalTitle, envvar.DisableTerminalTitleCC); !envvar.Truthy(off) { // as a terminal asks for it
			meta[core.MetaTitle] = "true"
		}
		if files := mentioned(in.Text, in.Mentions); len(files) > 0 {
			meta[core.MetaFileMentions] = strings.Join(files, "\n")
		}
		if err := withEffort(meta, in.Effort, func() string {
			if in.Model != "" {
				return in.Model
			}
			_, name := s.api.ConversationModel(r.Context(), "", p.agent)
			return name
		}); err != nil {
			return err
		}
		session, err := s.sessionWith(r.Context(), p, in.Model, meta)
		if err != nil {
			return err
		}
		o.about = about // before: the daemon may take it and the answer be lost
		ref, err := s.api.SubmitTask(r.Context(), p.agent, client.TaskSubmit{SessionID: session, Input: in.Text, Execution: &exec, Metadata: meta}, key)
		if err != nil {
			s.unused(r.Context(), session, err)
			// An earlier try can have begun it, with a session of its own.
			if ref = s.earlier(r.Context(), session, key, err); ref == nil {
				return err
			}
		}
		slog.Info("web: a conversation began", "device", device.ID, "name", device.Name, "folder", p.dir, "task_id", ref.TaskID)
		begun, err := s.sessionOf(r.Context(), ref.TaskID, func(t *core.Task) error {
			if t.Input != in.Text { // the key was used before, by a server that has ended
				return other
			}
			return nil
		})
		if err != nil {
			return err
		}
		o.out = &sent{TaskID: ref.TaskID, SessionID: begun}
	}
	answer(w, http.StatusAccepted, o.out)
	return nil
}

// sessionWith makes the session of a conversation that begins with another model than
// the folder's, "" for one of its own.
func (s *Server) sessionWith(ctx context.Context, p *place, name string, meta map[string]string) (string, error) {
	if name == "" {
		return "", nil
	}
	provider, now, all, err := s.models(ctx, "", p.agent, meta)
	switch {
	case err != nil:
		return "", err
	case name == now:
		return "", nil
	case !slices.Contains(all, name):
		return "", refuse(http.StatusForbidden, "not_offered", "This model cannot be chosen from here. Begin the conversation in the terminal and choose it with /model.")
	}
	sess, err := s.api.CreateSessionOn(ctx, p.agent, p.dir, name, provider)
	if err != nil {
		return "", err
	}
	return sess.ID, nil
}

// unused takes away the session of a conversation that the daemon refused to
// begin. After another error it may have begun.
func (s *Server) unused(ctx context.Context, session string, err error) {
	var no *client.APIError
	if session != "" && errors.As(err, &no) && no.Status < http.StatusInternalServerError {
		_ = s.api.DeleteSession(context.WithoutCancel(ctx), session)
	}
}

// earlier is the turn that a try with the same key began, nil without one. The
// daemon knows a try again only by the same session, and this one was made anew.
func (s *Server) earlier(ctx context.Context, session, key string, err error) *client.TaskRef {
	var no *client.APIError
	if session == "" || !errors.As(err, &no) || no.Status != http.StatusConflict {
		return nil
	}
	tasks, err := s.api.ListTasks(ctx, map[string]string{"roots": "true", "order": "desc", "limit": "200"})
	if err != nil {
		return nil
	}
	for _, t := range tasks {
		if t.IdempotencyKey == key {
			return &client.TaskRef{TaskID: t.ID}
		}
	}
	return nil
}

// sessionOf waits for the conversation of a turn that begins one.
func (s *Server) sessionOf(ctx context.Context, id string, check func(*core.Task) error) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, sessionAppear)
	defer cancel()
	for {
		t, err := s.api.GetTask(ctx, id)
		if err == nil {
			err = check(t)
		}
		if err != nil {
			return "", err
		}
		if t.SessionID != "" {
			return t.SessionID, nil
		}
		if t.State.Terminal() {
			return "", refuse(http.StatusConflict, "not_begun", "The conversation did not begin: "+visible(t.Error)+".")
		}
		select {
		case <-ctx.Done():
			return "", refuse(http.StatusServiceUnavailable, "busy", "Your computer is busy: the conversation begins later. It will be in the list.")
		case <-time.After(50 * time.Millisecond):
		}
	}
}
