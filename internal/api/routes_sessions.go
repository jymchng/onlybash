package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/fabric"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// sessionCreate is the request body for POST /v1/agents/{id}/sessions.
type sessionCreate struct {
	Model        string   `json:"model"`
	Provider     string   `json:"provider"`
	Capabilities []string `json:"capabilities"`
	Workspace    string   `json:"workspace"`
}

// transcriptBody is the body for PUT /v1/sessions/{id}/transcript.
type transcriptBody struct {
	Entries []map[string]any `json:"entries"`
	Content string           `json:"content"`
	// ImagesFrom is the session the entries were copied from: its copies of
	// the images they name are copied too (PRD-073).
	ImagesFrom string `json:"images_from"`
}

func (s *Server) mountSessionRoutes(r chi.Router) {
	r.Post("/agents/{agent_id}/sessions", s.createSession)
	r.Get("/sessions", s.listSessions)
	r.Post("/sessions/search", s.searchSessions)
	r.Post("/sessions/details", s.sessionDetails)
	r.Get("/sessions/{session_id}", s.getSession)
	r.Patch("/sessions/{session_id}", s.patchSession)
	r.Get("/sessions/{session_id}/transcript", s.getTranscript)
	r.Put("/sessions/{session_id}/transcript", s.personsOwn(s.putTranscript))
	r.Post("/sessions/{session_id}/compact", s.compactSession)
	r.Post("/sessions/{session_id}/subtasks", s.postSubtask)
	r.Post("/sessions/{session_id}/hooks", s.sessionHook)
	r.Get("/sessions/{session_id}/rewind", s.getRewind)
	r.Post("/sessions/{session_id}/opened", s.personsOwn(s.postOpened))
	r.Post("/sessions/{session_id}/rewind", s.personsOwn(s.postRewind))
	r.Get("/sessions/{session_id}/diff", s.getDiff)
	r.Post("/sessions/{session_id}/goal/check", s.checkGoal)
	r.Post("/sessions/{session_id}/aside", s.askAside)
	r.Put("/sessions/{session_id}/goal", s.personsOwn(s.putGoal))
	r.Patch("/sessions/{session_id}/goal", s.personsOwn(s.patchGoal))
	r.Delete("/sessions/{session_id}/goal", s.personsOwn(s.deleteGoal))
	r.Post("/sessions/{session_id}/heartbeat", s.heartbeatSession)
	r.Post("/sessions/{session_id}/pause", s.pauseSession)
	r.Post("/sessions/{session_id}/close", s.closeSession)
	r.Delete("/sessions/{session_id}", s.deleteSession)
	r.Get("/sessions/{session_id}/checkpoints", s.listCheckpoints)
}

func (s *Server) createSession(w http.ResponseWriter, r *http.Request) {
	agent, err := s.deps.Store.GetAgent(r.Context(), pathID(r, "agent_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	var in sessionCreate
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &in); err != nil {
			respondError(w, r, err)
			return
		}
	}
	now := core.Now()
	ttl := 30 * time.Second
	if s.deps.Config != nil && s.deps.Config.LeaseTTL > 0 {
		ttl = s.deps.Config.LeaseTTL
	}
	machine := "machine-local"
	transport := "memory"
	if s.deps.Config != nil {
		machine = s.deps.Config.MachineID
		transport = s.deps.Config.Transport
	}
	sess := &core.Session{
		ID:        core.NewID(core.PrefixSession),
		AgentID:   agent.ID,
		MachineID: machine,
		Runtime:   core.RuntimeFreehand,
		Model:     firstNonEmpty(in.Model, agent.Model),
		Provider:  firstNonEmpty(in.Provider, agent.Provider),
		Status:    core.SessionRunning,
		Resources: core.Resources{
			MaxTokens:  agent.Execution.MaxTokens,
			MaxRuntime: agent.Execution.MaxRuntimeSec,
			MaxCost:    agent.Execution.MaxBudgetUSD,
			StartedAt:  now,
		},
		Workspace:    in.Workspace,
		Capabilities: append([]string{}, in.Capabilities...),
		LeaseExpiry:  now.Add(ttl),
		HeartbeatAt:  now,
		Version:      1,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if len(sess.Capabilities) == 0 {
		sess.Capabilities = agent.Capabilities
	}
	sess.Endpoint = core.Endpoint{Transport: transport, Subject: core.SubjectFor(sess.ID)}
	if s.fromProgram(r) {
		s.programs.add(sess.ID, s.conversationOf(r))
	}
	if err := s.deps.Store.CreateSession(r.Context(), sess); err != nil {
		respondError(w, r, err)
		return
	}
	if s.deps.Fabric != nil {
		_ = s.deps.Fabric.Registry().Register(r.Context(), sess, ttl)
	}
	s.PublishNotification(Notification{Type: "session.changed", SessionID: sess.ID, AgentID: sess.AgentID})
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit", 0, maxListLimit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	alive, err := queryBool(r, "alive", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	named, err := queryBool(r, "named", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	archived, err := queryBool(r, "archived", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	count, err := queryBool(r, "count", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	slim, err := queryBool(r, "slim", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	q, err := parseListQuery(r)
	if err != nil {
		respondError(w, r, err)
		return
	}
	f := store.SessionFilter{
		AgentID:    queryString(r, "agent_id"),
		MachineID:  queryString(r, "machine_id"),
		SpawnedBy:  queryString(r, "spawned_by"),
		Status:     core.SessionStatus(queryString(r, "status")),
		ProjectDir: queryString(r, "project_dir"),
		AliveOnly:  alive,
		Named:      named,
		Archived:   archived,
		Descending: q.desc,
		Page:       q.page,
		Limit:      limit,
	}
	sessions, err := s.deps.Store.ListSessions(r.Context(), f)
	if err != nil {
		respondError(w, r, err)
		return
	}
	out := sessions
	if out == nil {
		out = []*core.Session{}
	}
	if count {
		writeJSON(w, http.StatusOK, map[string]int{"count": len(out)})
		return
	}
	next := nextCursor(out, limit, q.desc, func(sess *core.Session) (time.Time, string) {
		return sess.CreatedAt, sess.ID
	})
	if slim {
		for _, sess := range out {
			sess.Endpoint = core.Endpoint{}
			sess.Capabilities = nil
			sess.Resources = core.Resources{}
		}
	}
	listPage(w, "sessions", out, next)
}

func (s *Server) getSession(w http.ResponseWriter, r *http.Request) {
	sess, err := s.deps.Store.GetSession(r.Context(), pathID(r, "session_id"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	// Refresh the meter's wall-clock component for the response.
	sess.Resources.ElapsedSec = int64(core.Now().Sub(sess.Resources.StartedAt).Seconds())
	if s.effectiveMode != nil && sess.Remote == nil {
		sess.EffectiveMode = s.effectiveMode(r.Context(), sess)
	}
	sess.PermissionMode = s.sessionPermissionMode(r.Context(), sess.ID)
	if s.controlSocket != nil && sess.Remote == nil {
		addr, err := s.controlSocket(sess.ID)
		sess.ControlSocket = addr
		if err != nil {
			sess.ControlSocketError = err.Error()
		}
	}
	writeJSON(w, http.StatusOK, sess)
}

// sessionPermissionMode is the mode a session runs with: the one set with
// PATCH (shift+tab in a terminal) or by a turn, else the one of a turn that
// has not started yet; empty when neither is known. The mode that a run of
// `onlybash -p` has for itself is not the session's.
func (s *Server) sessionPermissionMode(ctx context.Context, id string) core.PermissionMode {
	if m, ok := s.modes.Own(id); ok && m != "" {
		return m
	}
	if t, err := LastModeTask(ctx, s.deps.Store, id); err == nil && t != nil {
		return t.Execution.PermissionMode
	}
	return ""
}

// LastModeTask is the session's latest task that names a permission mode, a
// subagent's own only when no other does; nil when none does. A workflow
// phase's mode is the phase's, not the session's, and that of a run of
// `onlybash -p` the run's, unless it began the conversation.
func LastModeTask(ctx context.Context, st store.Store, sessionID string) (*core.Task, error) {
	tasks, err := st.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		return nil, err
	}
	var sub *core.Task
	for i := len(tasks) - 1; i >= 0; i-- {
		t := tasks[i]
		if t.Execution.PermissionMode == "" || t.Metadata[core.MetaWorkflowRunID] != "" {
			continue
		}
		if t.ParentTaskID == "" {
			if first := slices.IndexFunc(tasks, func(t *core.Task) bool { return t.ParentTaskID == "" }); t.Metadata["await_background_agents"] == "true" && t.Metadata[core.MetaSchedule] == "" && i != first {
				continue
			}
			return t, nil
		}
		if sub == nil {
			sub = t
		}
	}
	return sub, nil
}

func (s *Server) heartbeatSession(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	ttl := 30 * time.Second
	if s.deps.Config != nil && s.deps.Config.LeaseTTL > 0 {
		ttl = s.deps.Config.LeaseTTL
	}
	if err := s.deps.Store.HeartbeatSession(r.Context(), id, core.Now(), ttl); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) pauseSession(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	sess, err := s.deps.Store.GetSession(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if sess.Status == core.SessionStopped {
		respondError(w, r, errConflict("session is closed"))
		return
	}
	sess.Status = core.SessionPaused
	sess.UpdatedAt = core.Now()
	if err := s.deps.Store.UpdateSession(r.Context(), sess, sess.Version); err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) closeSession(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	sess, err := s.deps.Store.GetSession(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if sess.Status == core.SessionStopped && !sess.Background {
		respondError(w, r, errConflict("session is already closed"))
		return
	}
	sess.SetBackground(false)
	sess.Status = core.SessionStopped
	sess.UpdatedAt = core.Now()
	if err := s.deps.Store.UpdateSession(r.Context(), sess, sess.Version); err != nil {
		respondError(w, r, err)
		return
	}
	// Keep the session row (so repeated closes conflict rather than 404); the
	// fabric registry is what must stop routing to it.
	pruneFromRegistry(r.Context(), s.deps.Fabric, id)
	writeJSON(w, http.StatusOK, sess)
}

// deleteSession deletes a session completely: running turns (and their
// subagents) are cancelled, then the session, its tasks, events,
// checkpoints and approvals, its subagents' sessions and the sessions'
// folders (transcript, scratch workspace, memory) are removed, so it is
// gone from every list and cannot be resumed.
func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	ctx := r.Context()
	onHost, err := queryBool(r, "on_host", false)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := s.agentMayDelete(r, id, onHost); err != nil {
		respondError(w, r, err)
		return
	}
	if onHost {
		// A mirror of a session on another host: delete it there too
		// (without on_host only the mirror goes; the session keeps
		// running on its host).
		if s.remote == nil {
			respondError(w, r, errBadRequest("this server has no remote hosts"))
			return
		}
		if err := s.remote.DeleteOnHost(ctx, id); err != nil {
			respondError(w, r, err)
			return
		}
	}
	// Collect the session's tasks and their descendants through the store's
	// parent/session indexes rather than scanning every task.
	if owned, err := s.sessionTaskTree(ctx, id); err == nil {
		for _, t := range owned {
			if !t.State.Terminal() && s.CancelTask != nil {
				s.CancelTask(t.ID)
			}
		}
		// What still runs would write its end after the deletion.
		for wait := time.Now().Add(10 * time.Second); s.anyActive(owned) && time.Now().Before(wait) && ctx.Err() == nil; {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if err := s.PurgeSession(ctx, id); err != nil && !errors.Is(err, errFolderLeft) {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// FromCommand is the person check's answer for a process below a session.
const FromCommand = "this one was started by a command, a hook or an MCP server that OnlyBash runs"

// FromHidden is its answer when nobody can be seen at the other end while such
// programs run: it may be one of them.
const FromHidden = "the sender of this cannot be told from a command, a hook or an MCP server that OnlyBash runs now; with a tunnel of your own, forward to the socket ~/.onlybash/daemon/api.sock instead of the port"

// agentMayDelete refuses to delete a conversation for a process below a
// session: bypass mode ends, and what it deleted stays deleted. Such a process
// may be OnlyBash itself, cleaning up: a run with --no-session-persistence,
// which every task of its session tells, or a session made for a run that did
// not start, which has no task and nobody's name. A mirror is no conversation.
// Who is at another computer is not known here; its own daemon asks there.
func (s *Server) agentMayDelete(r *http.Request, id string, onHost bool) error {
	if !s.fromProgram(r) {
		return nil
	}
	sess, err := s.deps.Store.GetSession(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err == nil && sess.Remote != nil && !onHost {
		return nil
	}
	tasks, terr := s.deps.Store.ListTasks(r.Context(), store.TaskFilter{SessionID: id})
	if terr != nil {
		return terr
	}
	own := !onHost && !slices.ContainsFunc(tasks, func(t *core.Task) bool {
		return t.Metadata["no_session_persistence"] != "true" && t.Metadata["no_spending"] != "true"
	})
	if err == nil && len(tasks) == 0 && (sess.Title != "" || sess.Background || sess.Pinned || sess.SpawnedBy != nil) {
		own = false
	}
	if own {
		return nil
	}
	return errUnprocessable("the conversation is not deleted: only you can do that, in any permission mode, and a command, a hook or an MCP server that OnlyBash runs asked for this. Do it yourself in a terminal of your own: onlybash agents, then ctrl+x twice on the conversation")
}

var errFolderLeft = errors.New("the conversation is deleted, but not its folder")

// PurgeSession deletes a session in which nothing runs, with its subagents'
// sessions, from the store and the disk.
func (s *Server) PurgeSession(ctx context.Context, id string) error {
	removed, err := s.deps.Store.PurgeSession(ctx, id)
	if err != nil {
		return err
	}
	for _, sid := range removed {
		pruneFromRegistry(ctx, s.deps.Fabric, sid)
		if s.rewinder != nil {
			s.rewinder.ForgetSession(ctx, sid)
		}
		if dir, derr := s.transcriptDir(sid); derr == nil && sid != "" {
			if derr = disk.RemoveFolder(filepath.Dir(dir)); derr != nil {
				err = errs.Errorf("%w: %w", errFolderLeft, derr)
			}
			_ = os.RemoveAll(filepath.Join(config.Home(), "tasks", sid)) // what it shared with its agents
		}
	}
	return err
}

// SetCleanup installs the plan of the cleanup and who hears of a session that
// a terminal opens.
func (s *Server) SetCleanup(plan func(context.Context) *core.CleanupPlan, viewed func(sessionID string)) {
	s.cleanup, s.viewed = plan, viewed
}

// getCleanup is GET /v1/cleanup: which conversations the next cleanup deletes
// (setting cleanupPeriodDays). It deletes nothing.
func (s *Server) getCleanup(w http.ResponseWriter, r *http.Request) {
	if s.cleanup == nil {
		respondError(w, r, errNotFound("cleanup"))
		return
	}
	writeJSON(w, http.StatusOK, s.cleanup(r.Context()))
}

// PurgeRefused says why nothing of a project is deleted or listed: 409.
type PurgeRefused string

func (e PurgeRefused) Error() string { return string(e) }

// SetPurge installs what lists, and with items deletes, what is kept about one
// project.
func (s *Server) SetPurge(fn func(ctx context.Context, path string, items []string) (*core.PurgePlan, error)) {
	s.purge = fn
}

// getPurge is GET /v1/purge?path=, or ?all=1 for every project: what
// `onlybash purge` would delete. It deletes nothing.
func (s *Server) getPurge(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	s.answerPurge(w, r, q.Get("path"), q.Get("all") == "1", nil)
}

// postPurge is POST /v1/purge: it deletes the items of the plan that the
// request names, and nothing else.
func (s *Server) postPurge(w http.ResponseWriter, r *http.Request) {
	if s.refuseWhileDraining(w, r) {
		return
	}
	if why := s.whyNoPerson(r); why != "" {
		respondError(w, r, errUnprocessable("nothing is deleted: only you can do that, from a terminal or a script of your own, and "+why))
		return
	}
	var in struct {
		Path  string   `json:"path"`
		All   bool     `json:"all"`
		Items []string `json:"items"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if len(in.Items) == 0 {
		respondError(w, r, errBadRequest("items: name what to delete, from GET /v1/purge"))
		return
	}
	s.answerPurge(w, r, in.Path, in.All, in.Items)
}

func (s *Server) answerPurge(w http.ResponseWriter, r *http.Request, path string, all bool, items []string) {
	if s.purge == nil {
		respondError(w, r, errNotFound("purge"))
		return
	}
	switch {
	case all && path != "":
		respondError(w, r, errBadRequest("path and all exclude each other"))
		return
	case all:
		path = core.EveryProject
	case !filepath.IsAbs(path):
		respondError(w, r, errBadRequest("path must be absolute"))
		return
	}
	plan, err := s.purge(r.Context(), path, items)
	var no PurgeRefused
	if errors.As(err, &no) {
		err = errConflict(string(no))
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) anyActive(tasks []*core.Task) bool {
	for _, t := range tasks {
		if s.TaskActive != nil && s.TaskActive(t.ID) {
			return true
		}
	}
	return false
}

// pruneFromRegistry removes a session endpoint from the live routing index
// without deleting its durable row, keeping repeated closes a conflict rather
// than a 404.
func pruneFromRegistry(ctx context.Context, f fabric.Fabric, id string) {
	if f == nil {
		return
	}
	_ = f.Registry().Unregister(context.WithoutCancel(ctx), id)
}

func (s *Server) listCheckpoints(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	limit, err := queryInt(r, "limit", 0, maxListLimit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	cps, err := s.deps.Store.ListCheckpoints(r.Context(), id, limit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if cps == nil {
		cps = []*core.Checkpoint{}
	}
	list(w, "checkpoints", cps)
}

// transcriptDir returns the directory that holds a session's transcript.
func (s *Server) transcriptDir(sessionID string) (string, error) {
	root := ".onlybash"
	if s.deps.Config != nil && s.deps.Config.DataDir != "" {
		root = s.deps.Config.DataDir
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	return filepath.Join(abs, "sessions", sessionID, "memory"), nil
}

func (s *Server) getTranscript(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	if _, err := s.deps.Store.GetSession(r.Context(), id); err != nil {
		respondError(w, r, err)
		return
	}
	dir, err := s.transcriptDir(id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	path := filepath.Join(dir, "transcript.json")
	if s.sendTranscript(w, r, path) {
		return
	}
	// Damaged, as by a power cut: opening it mends what can be mended.
	if _, err := s.deps.Unsaved.Open(path); err != nil {
		respondError(w, r, err)
		return
	}
	if !s.sendTranscript(w, r, path) {
		respondError(w, r, errBadRequest("transcript is not valid JSON"))
	}
}

// sendTranscript answers with the transcript at path, or reports false, with no
// answer, when it is not valid JSON.
func (s *Server) sendTranscript(w http.ResponseWriter, r *http.Request, path string) bool {
	q := r.URL.Query()
	if b, ok := s.deps.Unsaved.Get(path); ok { // the file is behind
		if q.Has("tail") || q.Has("offset") || q.Has("limit") {
			return s.transcriptWindow(w, r, bytes.NewReader(b), q)
		}
		calls.SetHeader(w.Header(), "Content-Type", "application/json")
		_, _ = w.Write(b)
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			respondError(w, r, errNotFound("transcript"))
			return true
		}
		respondError(w, r, err)
		return true
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		respondError(w, r, err)
		return true
	}
	if q.Has("tail") || q.Has("offset") || q.Has("limit") {
		return s.transcriptWindow(w, r, f, q)
	}
	// The file is already the document (PRD-049): check it and send its
	// bytes, with an ETag so an unchanged transcript costs a 304.
	etag := fmt.Sprintf(`"%x-%x"`, fi.Size(), fi.ModTime().UnixNano())
	if match := r.Header.Get("If-None-Match"); match != "" && match == etag {
		calls.SetHeader(w.Header(), "ETag", etag)
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	// One buffer of the right size: growing one would hold several copies.
	var buf bytes.Buffer
	buf.Grow(int(fi.Size()) + bytes.MinRead)
	if _, err := buf.ReadFrom(f); err != nil {
		respondError(w, r, err)
		return true
	}
	data := buf.Bytes()
	if !json.Valid(data) || bytes.TrimSpace(data)[0] != '{' {
		return false
	}
	calls.SetHeader(w.Header(), "Content-Type", "application/json")
	calls.SetHeader(w.Header(), "ETag", etag)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
	return true
}

// TranscriptWindow is GET …/transcript?tail=N or ?offset=O&limit=L: some of
// the entries, with where they sit among all of them (PRD-049).
type TranscriptWindow struct {
	Version int               `json:"version,omitempty"`
	Entries []json.RawMessage `json:"entries"`
	Total   int               `json:"total"`
	Offset  int               `json:"offset"`
}

// transcriptWindow streams the entries array, keeping only the requested
// ones, so memory follows the window, not the file. It reports false, with no answer,
// when the file is not valid JSON.
func (s *Server) transcriptWindow(w http.ResponseWriter, r *http.Request, f io.Reader, q url.Values) bool {
	num := func(k string) (int, bool) {
		v := q.Get(k)
		if v == "" {
			return 0, true
		}
		n, err := strconv.Atoi(v)
		return n, err == nil && n >= 0
	}
	tail, ok1 := num("tail")
	offset, ok2 := num("offset")
	limit, ok3 := num("limit")
	if !ok1 || !ok2 || !ok3 {
		respondError(w, r, errBadRequest("tail, offset and limit must be non-negative integers"))
		return true
	}
	out := TranscriptWindow{Entries: []json.RawMessage{}}
	dec := json.NewDecoder(f)
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return false
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return false
		}
		switch t {
		case "version":
			if err := dec.Decode(&out.Version); err != nil {
				return false
			}
		case "entries":
			t, err := dec.Token()
			if err == nil && t == nil {
				continue // null: no entries
			}
			if err != nil || t != json.Delim('[') {
				return false
			}
			var ring []json.RawMessage // the last tail entries, circular
			next := 0
			for i := 0; dec.More(); i++ {
				var raw json.RawMessage
				if err := dec.Decode(&raw); err != nil {
					return false
				}
				switch {
				case q.Has("tail"):
					if tail == 0 {
						continue
					}
					if len(ring) < tail {
						ring = append(ring, raw)
					} else {
						ring[next] = raw
						next = (next + 1) % tail
					}
				case i >= offset && (limit == 0 || i < offset+limit):
					out.Entries = append(out.Entries, raw)
				}
				out.Total = i + 1
			}
			if _, err := dec.Token(); err != nil {
				return false
			}
			if q.Has("tail") {
				out.Entries = append(append(out.Entries, ring[next:]...), ring[:next]...)
				out.Offset = out.Total - len(ring)
			} else {
				out.Offset = min(offset, out.Total)
			}
		default:
			var skip json.RawMessage
			if err := dec.Decode(&skip); err != nil {
				return false
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
	return true
}

func (s *Server) putTranscript(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	sess, err := s.deps.Store.GetSession(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	var in transcriptBody
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if len(in.Entries) == 0 && in.Content == "" {
		respondError(w, r, errBadRequest("entries or content is required"))
		return
	}
	dir, err := s.transcriptDir(id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		respondError(w, r, err)
		return
	}
	if in.ImagesFrom != "" {
		src, err := s.deps.Store.GetSession(r.Context(), in.ImagesFrom)
		if err != nil {
			respondError(w, r, err)
			return
		}
		if (len(src.SkillHooks)+len(src.SkillFolders) > 0 || src.Restricted && !sess.Restricted) && src.ID != id {
			// Before the entries: no copy without the skills' guards.
			sess.SkillHooks, sess.SkillFolders, sess.Restricted = src.SkillHooks, src.SkillFolders, src.Restricted || sess.Restricted
			if err := s.deps.Store.UpdateSession(r.Context(), sess, sess.Version); err != nil {
				respondError(w, r, err)
				return
			}
			sess.Version++
		}
		from, err := s.transcriptDir(in.ImagesFrom)
		if err == nil {
			err = runtime.CopyImages(filepath.Dir(from), filepath.Dir(dir), in.Entries)
		}
		if err != nil {
			respondError(w, r, err)
			return
		}
	}
	payload := map[string]any{
		"session_id": id,
		"updated_at": core.Now(),
	}
	if len(in.Entries) > 0 {
		payload["entries"] = in.Entries
	}
	if in.Content != "" {
		payload["content"] = in.Content
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		respondError(w, r, err)
		return
	}
	path := filepath.Join(dir, "transcript.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		respondError(w, r, err)
		return
	}
	if err := s.deps.Unsaved.Replace(path, func() error { return disk.Rename(tmp, path) }); err != nil {
		respondError(w, r, err)
		return
	}
	sess.MemoryRef = "file://" + path
	sess.UpdatedAt = core.Now()
	_ = s.deps.Store.UpdateSession(r.Context(), sess, sess.Version)
	writeJSON(w, http.StatusOK, payload)
}

// patchSession changes a session: {"title":"…"} ("" clears it),
// {"background":true}, {"permission_mode":"plan"} or {"model":"…",
// "provider":"…"} (the per-session /model choice; "" falls back to the
// agent's).
func (s *Server) patchSession(w http.ResponseWriter, r *http.Request) {
	id := pathID(r, "session_id")
	var in struct {
		Title          *string              `json:"title"`
		Background     *bool                `json:"background"`
		PermissionMode *core.PermissionMode `json:"permission_mode"`
		Model          *string              `json:"model"`
		Provider       *string              `json:"provider"`
		Pinned         *bool                `json:"pinned"`
		Archived       *bool                `json:"archived"`
		CopyOf         string               `json:"copy_of"` // with Background: a copy beside it, else a branch
		// Source and Confirmed go with Model, for the hooks around a switch.
		Source    string `json:"source"`
		Confirmed bool   `json:"confirmed"`
		Question  string `json:"question"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		respondError(w, r, err)
		return
	}
	if in.Title == nil && in.Background == nil && in.Pinned == nil && in.Archived == nil && in.CopyOf == "" && in.PermissionMode == nil && in.Model == nil && in.Provider == nil {
		respondError(w, r, errBadRequest("title, background, pinned, archived, permission_mode, model or provider is required"))
		return
	}
	if in.Model != nil {
		*in.Model = strings.TrimSpace(*in.Model)
	}
	if in.Provider != nil {
		*in.Provider = strings.TrimSpace(*in.Provider)
		if cfg := s.providers(); *in.Provider != "" && cfg != nil {
			if _, _, ok := cfg.LookupProvider(*in.Provider); !ok {
				respondError(w, r, errBadRequest(config.NotDefined(*in.Provider)))
				return
			}
		}
	}
	if in.Model != nil || in.Provider != nil || in.CopyOf != "" {
		if err := s.decidesFor(r, id); err != nil {
			respondError(w, r, err)
			return
		}
	}
	if in.PermissionMode != nil {
		m, ok := core.ParsePermissionMode(string(*in.PermissionMode))
		if !ok || m == "" {
			respondError(w, r, errBadRequest("permission_mode must be auto, manual, acceptEdits, plan, dontAsk or bypassPermissions"))
			return
		}
		*in.PermissionMode = m
		if s.loosens(r.Context(), id, m) {
			if err := s.decidesFor(r, id); err != nil {
				respondError(w, r, err)
				return
			}
		}
	}
	if in.Title != nil {
		*in.Title = strings.TrimSpace(*in.Title)
		if len(*in.Title) > 120 {
			respondError(w, r, errBadRequest("title must be at most 120 characters"))
			return
		}
	}
	from, sw, err := s.switchOf(r.Context(), id, in.Model, in.Provider, in.Source, in.Confirmed, in.Question)
	if err != nil {
		respondError(w, r, err)
		return
	}
	reply := func(sess *core.Session) { writeJSON(w, http.StatusOK, sess) }
	if sw == nil && in.Model != nil && in.Question != "" && !in.Confirmed { // the same model of another provider
		respondError(w, r, refusedSwitch(ModelSwitchAnswer{Ask: true, Reason: in.Question}))
		return
	}
	if sw != nil {
		answer := s.modelSwitch.BeforeModelSwitch(r.Context(), from, *sw)
		if answer.Refused {
			respondError(w, r, refusedSwitch(answer))
			return
		}
		reply = func(sess *core.Session) {
			s.modelSwitch.AfterModelSwitch(r.Context(), sess, *sw)
			writeJSON(w, http.StatusOK, struct {
				*core.Session
				Messages []string `json:"hook_messages,omitempty"`
			}{sess, answer.Messages})
		}
	}
	var unsaved string
	if in.PermissionMode != nil {
		if unsaved, err = s.setSessionPermissionMode(r.Context(), id, *in.PermissionMode); err != nil {
			respondError(w, r, err)
			return
		}
		if in.Title == nil && in.Background == nil && in.Pinned == nil && in.Archived == nil && in.CopyOf == "" && in.Model == nil && in.Provider == nil {
			s.replyMode(w, r, id, *in.PermissionMode, unsaved)
			return
		}
	}
	// Retry on a concurrent heartbeat bumping the version.
	for attempt := 0; ; attempt++ {
		sess, err := s.deps.Store.GetSession(r.Context(), id)
		if err != nil {
			respondError(w, r, err)
			return
		}
		if in.Title != nil {
			sess.Title, sess.TitleAuto = *in.Title, false
		}
		if in.Background != nil {
			sess.SetBackground(*in.Background)
		}
		if in.CopyOf != "" {
			sess.CopyOf, sess.Branched = in.CopyOf, in.Background == nil
		}
		if in.Pinned != nil {
			sess.Pinned = *in.Pinned
		}
		if in.Archived != nil {
			sess.Archived = *in.Archived
		}
		if in.Model != nil {
			sess.Model = *in.Model
		}
		if in.Provider != nil {
			sess.Provider = *in.Provider
		}
		err = s.deps.Store.UpdateSession(r.Context(), sess, sess.Version)
		if err == nil {
			sess.Version++
			if unsaved != "" {
				sess.PermissionMode, sess.PermissionModeUnsaved = *in.PermissionMode, unsaved
			}
			reply(sess)
			return
		}
		if !errors.Is(err, store.ErrConflict) || attempt >= 3 {
			respondError(w, r, err)
			return
		}
	}
}

// unarchive brings an archived session back, since a message was sent to it.
func (s *Server) unarchive(ctx context.Context, id string) {
	for range 4 { // a heartbeat may change it meanwhile
		sess, err := s.deps.Store.GetSession(ctx, id)
		if err != nil || !sess.Archived {
			return
		}
		sess.Archived = false
		if err = s.deps.Store.UpdateSession(ctx, sess, sess.Version); !errors.Is(err, store.ErrConflict) {
			if err != nil {
				slog.Warn("bring an archived session back", "session_id", id, "err", err)
			}
			return
		}
	}
}

func (s *Server) workflowActive(ctx context.Context, sessionID string) bool {
	if s.workflows == nil {
		return false
	}
	runs, err := s.workflows.List(ctx, sessionID, []core.WorkflowRunState{
		core.WorkflowRunning, core.WorkflowPaused, core.WorkflowFailed,
	})
	return err == nil && len(runs) > 0
}

func (s *Server) sessionTaskTree(ctx context.Context, sessionID string) ([]*core.Task, error) {
	return SessionTaskTree(ctx, s.deps.Store, sessionID)
}

// SessionTaskTree returns the session's tasks and their subagent descendants.
// It asks the store for each session and then each task's children, so a
// store with parent indexes does not scan unrelated tasks.
func SessionTaskTree(ctx context.Context, st store.Store, sessionID string) ([]*core.Task, error) {
	roots, err := st.ListTasks(ctx, store.TaskFilter{SessionID: sessionID})
	if err != nil {
		return nil, err
	}
	out := make([]*core.Task, 0, len(roots))
	queue := append([]*core.Task(nil), roots...)
	seen := make(map[string]bool, len(roots))
	for _, t := range roots {
		seen[t.ID] = true
	}
	for len(queue) > 0 {
		t := queue[0]
		queue = queue[1:]
		out = append(out, t)
		var kids []*core.Task
		if ss, ok := st.(store.SubagentStore); ok {
			kids, err = ss.ListSubagents(ctx, t.ID, 0)
		} else {
			kids, err = st.ListTasks(ctx, store.TaskFilter{ParentTaskID: t.ID})
		}
		if err != nil {
			return nil, err
		}
		for _, k := range kids {
			if !seen[k.ID] {
				seen[k.ID] = true
				queue = append(queue, k)
			}
		}
	}
	return out, nil
}

// postOpened keeps the flags with which a terminal opened a conversation, until
// the person sends a prompt: what runs there meanwhile obeys them too.
func (s *Server) postOpened(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Metadata map[string]string `json:"metadata"`
	}
	err := decodeJSON(w, r, &in)
	if err == nil && s.extensions == nil {
		err = errNotFound("this server keeps no flags")
	}
	if err == nil {
		err = s.personal(r, "", in.Metadata)
	}
	if err == nil {
		if _, bad := config.ParseTaskFlag(in.Metadata["settings"], false); bad != nil {
			err = errBadRequest(bad.Error())
		}
	}
	if err == nil {
		err = s.extensions.Opened(r.Context(), pathID(r, "session_id"), in.Metadata)
	}
	if err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
