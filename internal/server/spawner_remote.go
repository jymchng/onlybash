package server

// spawn_session and session_status for sessions on other hosts (PRD-012).
// The remote server runs the session under its own agent, providers and
// settings; this daemon keeps a mirror (a session record whose id is
// "<host>:<remote id>" and whose Remote field says where it lives), and
// the host's follower keeps the mirror current and delivers notices.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/runtime"
)

// maxBundleUpload mirrors the host's cap on POST /v1/remote/bundles.
const maxBundleUpload = 200 << 20

// Hosts implements runtime.SessionSpawner.
func (sp *spawner) Hosts(ctx context.Context, check bool) []runtime.HostInfo {
	if sp.exec.srv.remote == nil {
		return nil
	}
	return sp.exec.srv.remote.hostInfos(ctx, check)
}

func (sp *spawner) spawnRemote(ctx context.Context, req runtime.SpawnRequest) (*runtime.SpawnResult, error) {
	hub := sp.exec.srv.remote
	if hub == nil {
		return nil, errors.New("this server cannot start sessions on other hosts")
	}
	host := req.Host
	cfg, ok := hub.reg.Config(host)
	if !ok && sp.exec.srv.inbox != nil {
		names := hub.reg.Names()
		if len(names) == 0 {
			return nil, errs.Errorf("no remote host %q (none are configured in settings remoteHosts), and no machine %q answered on the cluster fabric", host, host)
		}
		return nil, errs.Errorf("no remote host %q (hosts: %s), and no machine %q answered on the cluster fabric", host, strings.Join(names, ", "), host)
	}
	if !ok {
		names := hub.reg.Names()
		if len(names) == 0 {
			return nil, errs.Errorf("no remote host %q: none are configured (settings remoteHosts in ~/.onlybash/settings.json)", host)
		}
		return nil, errs.Errorf("no remote host %q; hosts: %s", host, strings.Join(names, ", "))
	}
	if !cfg.AllowSpawn {
		return nil, errs.Errorf("host %q does not allow spawning sessions: the user can set remoteHosts.%s.allowSpawn to true", host, host)
	}
	if cfg.MaxSessions > 0 && hub.activeMirrors(ctx, host) >= cfg.MaxSessions {
		return nil, errs.Errorf("host %q already runs %d sessions started from here (maxSessions %d); wait for one to finish or stop one", host, cfg.MaxSessions, cfg.MaxSessions)
	}
	if req.ToolCallID != "" {
		if prev := sp.findRemoteSpawned(ctx, host, req.ToolCallID); prev != nil {
			return prev, nil
		}
	}
	c, chk, err := hub.reg.Usable(ctx, host, true) // fresh: a daemon that has restarted since is found now, not by a failure half way
	if err != nil {
		return nil, err
	}
	ws := &runtime.SpawnWorkspace{}
	if req.Workspace != nil {
		*ws = *req.Workspace
		if ws.Git != nil {
			g := *ws.Git
			ws.Git = &g
		}
	}
	if ws.Dir == "" && ws.Git == nil {
		ws.Dir = req.ProjectDir
		if ws.Dir == "" {
			ws.Dir = cfg.DefaultProjectDir
		}
	}
	if ws.Git != nil && ws.Git.FromLocal {
		id, ref, err := sp.uploadBundle(ctx, c, ws.Git.IncludeUncommitted)
		if err != nil {
			return nil, errs.Errorf("send this project to %s: %w", host, err)
		}
		if ws.Git.Ref == "" {
			ws.Git.Ref = ref
		}
		ws.Git = &runtime.SpawnGitRepo{BundleID: id, Ref: ws.Git.Ref}
	}
	machine := ""
	if sp.exec.srv.Config != nil {
		machine = sp.exec.srv.Config.MachineID
	}
	body := remoteSpawnBody{
		Prompt: req.Prompt, Name: req.Name, Model: req.Model, Effort: req.Effort,
		PermissionMode: req.PermissionMode, Isolation: req.Isolation, Workspace: ws,
	}
	body.Origin.Host, body.Origin.SessionID, body.Origin.TaskID, body.Origin.ToolCallID = machine, sp.session.ID, sp.task.ID, req.ToolCallID
	body.Origin.ReadsMessages = contains(chk.Capabilities, "messages.back")
	key := ""
	if req.ToolCallID != "" {
		key = "spawn:" + machine + ":" + sp.session.ID + ":" + req.ToolCallID
	}
	var res runtime.SpawnResult
	spawn := func(ctx context.Context, c *client.Client) error { return c.RemoteSpawn(ctx, body, key, &res) }
	if key != "" { // else a second one would be a second session
		err = hub.untilAnswered(ctx, host, spawn)
	} else {
		err = spawn(ctx, c)
	}
	if err != nil {
		var ae *client.APIError
		if errors.As(err, &ae) {
			return nil, errs.Errorf("host %q refused the session: %s", host, ae.Message)
		}
		return nil, errs.Errorf("host %q: %w", host, err)
	}
	if !hostID.MatchString(res.SessionID) || res.TaskID != "" && !hostID.MatchString(res.TaskID) {
		return nil, errs.Errorf("host %q did not say which session it started (session %.60q, task %.60q)", host, res.SessionID, res.TaskID)
	}
	mirror, err := sp.ensureMirror(ctx, host, &res, req)
	if err != nil {
		return nil, err
	}
	hub.follow(host)
	out := &runtime.SpawnResult{
		SessionID: mirror.ID, TaskID: host + ":" + res.TaskID, Name: res.Name, Host: host,
		ProjectDir: res.ProjectDir, Status: "started", Worktree: res.Worktree, Existing: res.Existing,
	}
	if !res.Existing {
		sp.exec.recordEvent(ctx, sp.task, sp.session, core.Event{Type: "session.spawned", Data: map[string]any{
			"session_id": out.SessionID, "task_id": out.TaskID, "name": out.Name, "host": host,
			"project_dir": out.ProjectDir, "tool_call_id": req.ToolCallID,
		}})
	}
	return out, nil
}

// hostID is what a host may call a session or task: an id, which lists show
// and paths contain.
var hostID = lazyregexp.New(`^[A-Za-z0-9_-]{1,100}$`)

// ensureMirror creates (or finds) the local record of a remote session.
func (sp *spawner) ensureMirror(ctx context.Context, host string, res *runtime.SpawnResult, req runtime.SpawnRequest) (*core.Session, error) {
	boundSpawned(res)
	id := host + ":" + res.SessionID
	st := sp.exec.srv.Store
	if m, err := st.GetSession(ctx, id); err == nil {
		return m, nil
	}
	now := core.Now()
	m := &core.Session{
		ID:         id,
		Background: true,
		Title:      res.Name,
		MachineID:  host,
		Runtime:    core.RuntimeFreehand,
		Status:     core.SessionRunning,
		Workspace:  res.ProjectDir,
		Version:    1,
		CreatedAt:  now,
		UpdatedAt:  now,
		SpawnedBy: &core.SpawnOrigin{SessionID: sp.session.ID, TaskID: sp.task.ID, ToolCallID: req.ToolCallID,
			At: now, Notify: req.Notify},
		Remote: &core.RemoteRef{Host: host, SessionID: res.SessionID, Status: mirrorRunning,
			LastTaskID: res.TaskID, LastTaskState: core.TaskAccepted, LastBrief: previewLine(req.Prompt),
			ProjectDir: res.ProjectDir, UpdatedAt: now},
	}
	if err := st.CreateSession(ctx, m); err != nil {
		if existing, gerr := st.GetSession(ctx, id); gerr == nil {
			return existing, nil
		}
		return nil, errs.Errorf("record the session on %s: %w", host, err)
	}
	if sp.exec.onChange != nil {
		sp.exec.onChange(apiSessionChanged(m.ID))
	}
	return m, nil
}

// findRemoteSpawned is the mirror an earlier attempt of the same tool call
// made.
func (sp *spawner) findRemoteSpawned(ctx context.Context, host, toolCallID string) *runtime.SpawnResult {
	for _, m := range sp.exec.srv.remote.mirrors(ctx, host) {
		if m.SpawnedBy == nil || m.SpawnedBy.SessionID != sp.session.ID || m.SpawnedBy.ToolCallID != toolCallID {
			continue
		}
		return &runtime.SpawnResult{SessionID: m.ID, TaskID: host + ":" + m.Remote.LastTaskID, Name: m.Title, Host: host,
			ProjectDir: m.Remote.ProjectDir, Status: "started", Existing: true}
	}
	return nil
}

// pickMirror finds host's session named or numbered rest among list.
func pickMirror(list []*core.Session, host, rest string) (*core.Session, error) {
	want := strings.ToLower(rest)
	var hits []*core.Session
	for _, s := range list {
		if s.Remote == nil || s.Remote.Host != host {
			continue
		}
		if strings.ToLower(s.Remote.SessionID) == want {
			return s, nil
		}
		if strings.ToLower(s.Title) == want {
			hits = append(hits, s)
		}
	}
	if len(hits) == 0 {
		for _, s := range list {
			if s.Remote != nil && s.Remote.Host == host && s.Title != "" && strings.HasPrefix(strings.ToLower(s.Title), want) {
				hits = append(hits, s)
			}
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return nil, errs.Errorf("no session %q on %s among the sessions you spawned; call session_status action=list", rest, host)
	}
	return nil, errs.Errorf("%q names %d of your sessions on %s; use the id", rest, len(hits), host)
}

// describeMirror is session_status's view of a mirror, from what the
// follower last saw.
func describeMirror(m *core.Session) *runtime.SpawnedSession {
	r := m.Remote
	out := &runtime.SpawnedSession{
		SessionID: m.ID, Name: m.Title, Host: r.Host, ProjectDir: firstNonEmpty(r.ProjectDir, m.Workspace),
		Status: r.Status, LastTaskState: string(r.LastTaskState), StartedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
		Reason: r.Reason,
	}
	if m.SpawnedBy != nil {
		out.SpawnedBy = m.SpawnedBy.SessionID
	}
	if (r.Status == mirrorRunning || r.Status == mirrorNeedsInput) && r.LastTaskID != "" {
		out.CurrentTask = r.Host + ":" + r.LastTaskID
	}
	return out
}

// remoteStatus reads the session on its host now (a live read), updates
// the mirror and adds the usage from the host's completion events.
func (sp *spawner) remoteStatus(ctx context.Context, m *core.Session) *runtime.SpawnedSession {
	hub := sp.exec.srv.remote
	c, _, err := hub.reg.Usable(ctx, m.Remote.Host, false)
	if err != nil {
		f := &follower{hub: hub, host: m.Remote.Host}
		f.markUnreachable(ctx, []*core.Session{m}, err.Error())
		if cur, gerr := sp.exec.srv.Store.GetSession(ctx, m.ID); gerr == nil {
			m = cur
		}
		return describeMirror(m)
	}
	f := &follower{hub: hub, host: m.Remote.Host}
	f.refresh(ctx, c, m.ID)
	if cur, gerr := sp.exec.srv.Store.GetSession(ctx, m.ID); gerr == nil {
		m = cur
	}
	out := describeMirror(m)
	tasks, err := c.ListTasks(ctx, map[string]string{"session_id": m.Remote.SessionID})
	if err == nil {
		for _, t := range tasks {
			if t.ParentTaskID != "" {
				continue
			}
			events, eerr := c.Events(ctx, t.ID, 0)
			if eerr != nil {
				continue
			}
			for _, ev := range events {
				if ev.Type != "task.completed" {
					continue
				}
				out.Tokens += int64(numberOf(ev.Data["tokens"]))
				out.CostUSD += numberOf(ev.Data["cost_usd"])
				turns := int(numberOf(ev.Data["turns"]))
				if turns == 0 {
					turns = int(numberOf(ev.Data["turn"]))
				}
				out.Turns += turns
			}
		}
	}
	return out
}

// remoteStop cancels the session's running turns on its host.
func (sp *spawner) remoteStop(ctx context.Context, m *core.Session) (*runtime.SpawnedSession, error) {
	hub := sp.exec.srv.remote
	c, _, err := hub.reg.Usable(ctx, m.Remote.Host, false)
	if err != nil {
		return nil, err
	}
	tasks, err := c.ListTasks(ctx, map[string]string{"session_id": m.Remote.SessionID})
	if err != nil {
		return nil, errs.Errorf("host %q: %w", m.Remote.Host, err)
	}
	for _, t := range tasks {
		if t.ParentTaskID == "" && !t.State.Terminal() {
			if err := c.CancelTask(ctx, t.ID); err != nil && !client.IsConflict(err) {
				return nil, errs.Errorf("stop %s on %s: %w", t.ID, m.Remote.Host, err)
			}
		}
	}
	f := &follower{hub: hub, host: m.Remote.Host}
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.refresh(ctx, c, m.ID)
		cur, gerr := sp.exec.srv.Store.GetSession(ctx, m.ID)
		if gerr == nil {
			m = cur
		}
		if m.Remote.Status != mirrorRunning && m.Remote.Status != mirrorNeedsInput || time.Now().After(deadline) {
			return describeMirror(m), nil
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// remoteOutput is the session's latest transcript entries, read on its
// host.
func (sp *spawner) remoteOutput(ctx context.Context, m *core.Session, limit int) (map[string]any, error) {
	desc := sp.remoteStatus(ctx, m)
	out := map[string]any{"session": desc}
	hub := sp.exec.srv.remote
	c, _, err := hub.reg.Usable(ctx, m.Remote.Host, false)
	if err != nil {
		out["error"] = err.Error()
		return out, nil
	}
	if tr, err := c.Transcript(ctx, m.Remote.SessionID); err == nil {
		raw, _ := tr["entries"].([]any)
		total := len(raw)
		if len(raw) > limit {
			raw = raw[len(raw)-limit:]
		}
		rows := make([]map[string]any, 0, len(raw))
		for _, e := range raw {
			em, _ := e.(map[string]any)
			if em == nil {
				continue
			}
			row := map[string]any{"role": em["role"]}
			if c, _ := em["content"].(string); strings.TrimSpace(c) != "" {
				row["content"] = capText(strings.TrimSpace(c), outputEntryMax)
			}
			if n, _ := em["name"].(string); n != "" {
				row["tool"] = n
			}
			if calls, _ := em["tool_calls"].([]any); len(calls) > 0 {
				var names []string
				for _, call := range calls {
					if cm, _ := call.(map[string]any); cm != nil {
						if n, _ := cm["name"].(string); n != "" {
							names = append(names, n)
						}
					}
				}
				row["tool_calls"] = names
			}
			rows = append(rows, row)
		}
		out["entries"] = rows
		out["total_entries"] = total
	}
	if m.Remote.LastTaskID != "" {
		if res, err := c.Result(ctx, m.Remote.LastTaskID); err == nil && res.Output != "" {
			out["last_result"] = capText(res.Output, noticeAnswerMax)
		}
	}
	return out, nil
}

// uploadBundle sends this project's HEAD (and, asked to, a commit of its
// uncommitted work on a temporary branch) to the host as a git bundle. It
// returns the bundle id and the ref the clone should check out.
func (sp *spawner) uploadBundle(ctx context.Context, c *client.Client, uncommitted bool) (string, string, error) {
	dir := sp.task.Metadata[ProjectDirKey]
	if dir == "" {
		return "", "", errors.New("this session has no project folder")
	}
	git := func(args ...string) (string, error) {
		out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			return "", errs.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := git("rev-parse", "--verify", "HEAD"); err != nil {
		return "", "", errs.Errorf("%s is not a git repository with a commit", dir)
	}
	refs := []string{"HEAD"}
	checkout := ""
	if branch, err := git("symbolic-ref", "-q", "--short", "HEAD"); err == nil && branch != "" {
		refs = append(refs, branch)
		checkout = branch
	}
	if uncommitted {
		if sha, err := git("stash", "create"); err == nil && sha != "" {
			tmp := "onlybash-uncommitted-" + randomHex(4)
			if _, err := git("branch", tmp, sha); err != nil {
				return "", "", err
			}
			defer func() { _, _ = git("branch", "-D", tmp) }()
			refs = append(refs, tmp)
			checkout = tmp
		}
	}
	tmpDir, err := os.MkdirTemp("", "onlybash-bundle-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(tmpDir)
	path := filepath.Join(tmpDir, "project.bundle")
	sort.Strings(refs[1:])
	if _, err := git(append([]string{"bundle", "create", path}, refs...)...); err != nil {
		return "", "", err
	}
	fi, err := os.Stat(path)
	if err != nil {
		return "", "", err
	}
	if fi.Size() > maxBundleUpload {
		return "", "", errs.Errorf("the bundle is %d MiB, over the %d MiB limit", fi.Size()>>20, maxBundleUpload>>20)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", "", err
	}
	defer f.Close()
	id, err := c.UploadBundle(ctx, f, fi.Size())
	if err != nil {
		return "", "", err
	}
	return id, checkout, nil
}
