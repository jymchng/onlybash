package server

// The follower (PRD-012): one goroutine per remote host that keeps this
// daemon's mirrors of that host's sessions current. It follows the host's
// change stream (GET /v1/events/stream?session_id=a,b,…), reads the tasks
// of a mirrored session when it changes, and turns every finished
// top-level turn into the 010 notice for the local spawner, once: the
// mirror records the remote task ids already announced, so a reconnect
// that catches up never sends a notice twice. When the host cannot be
// reached the mirrors read "unreachable"; the remote sessions keep
// running, and the follower catches up when the host is back.

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// Follower timing; tests shorten them.
var (
	followerMinBackoff = time.Second
	followerMaxBackoff = 30 * time.Second
	// followerReconcile re-reads every mirror while a stream is open, in
	// case a notification was missed.
	followerReconcile = 30 * time.Second
	// followerPoll is the read interval for a host without the stream.
	followerPoll = 5 * time.Second
)

// maxNotified bounds the remote task ids a mirror remembers.
const maxNotified = 200

type follower struct {
	hub  *remoteHub
	host string
	kick chan struct{}
}

// follow starts host's follower, or wakes it to pick up a new mirror.
func (h *remoteHub) follow(host string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if f := h.followers[host]; f != nil {
		f.wake()
		return
	}
	if h.ctx.Err() != nil {
		return
	}
	f := &follower{hub: h, host: host, kick: make(chan struct{}, 1)}
	h.followers[host] = f
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		f.run(h.ctx)
	}()
}

// startFollowers follows every host this daemon has mirrors of (a restart
// resumes where the last run stopped).
func (h *remoteHub) startFollowers(ctx context.Context) {
	seen := map[string]bool{}
	for _, m := range h.mirrors(ctx, "") {
		if m.Remote.Via == mirrorViaFabric {
			continue // fed by answers on the fabric, not by polling a host
		}
		if !seen[m.Remote.Host] {
			seen[m.Remote.Host] = true
			h.follow(m.Remote.Host)
		}
	}
}

func (f *follower) wake() {
	select {
	case f.kick <- struct{}{}:
	default:
	}
}

// wait sleeps d (forever when 0) or until woken; false when ctx ends.
func (f *follower) wait(ctx context.Context, d time.Duration) bool {
	var timer <-chan time.Time
	if d > 0 {
		t := time.NewTimer(d)
		defer t.Stop()
		timer = t.C
	}
	select {
	case <-ctx.Done():
		return false
	case <-f.kick:
		return true
	case <-timer:
		return true
	}
}

func (f *follower) run(ctx context.Context) {
	backoff := followerMinBackoff
	for ctx.Err() == nil {
		mirrors := f.hub.mirrors(ctx, f.host)
		if len(mirrors) == 0 {
			if !f.wait(ctx, 0) {
				return
			}
			continue
		}
		c, chk, err := f.hub.reg.Usable(ctx, f.host, true)
		if err != nil {
			reason := chk.Reason
			if reason == "" {
				reason = err.Error()
			}
			f.markUnreachable(ctx, mirrors, reason)
			if !f.wait(ctx, backoff) {
				return
			}
			backoff = min(backoff*2, followerMaxBackoff)
			continue
		}
		backoff = followerMinBackoff
		byRemote := map[string]string{}
		ids := make([]string, 0, len(mirrors))
		for _, m := range mirrors {
			byRemote[m.Remote.SessionID] = m.ID
			ids = append(ids, m.Remote.SessionID)
		}
		// Catch up on whatever happened while nobody was watching.
		for _, m := range mirrors {
			f.refresh(ctx, c, m.ID)
		}
		f.watch(ctx, c, ids, byRemote)
	}
}

// watch follows the host's change stream until it ends, the mirror set
// changes, or ctx ends.
func (f *follower) watch(ctx context.Context, c *client.Client, ids []string, byRemote map[string]string) {
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stream, err := c.StreamNotifications(sctx, map[string]string{"session_id": strings.Join(ids, ",")})
	if err != nil {
		f.wait(ctx, followerMinBackoff)
		return
	}
	defer stream.Close()
	every := followerReconcile
	if stream.Status != 0 && stream.Status != 200 {
		every = followerPoll // no stream on this host: read on a timer
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	refreshAll := func() {
		for _, id := range byRemote {
			f.refresh(ctx, c, id)
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.kick:
			return
		case <-tick.C:
			refreshAll()
		case n, ok := <-stream.Notifications:
			if !ok {
				if stream.Status == 200 || stream.Status == 0 {
					return
				}
				stream.Notifications = nil // polling host: keep the timer
				continue
			}
			if id := byRemote[n.SessionID]; id != "" {
				f.refresh(ctx, c, id)
			}
		}
	}
}

func (f *follower) markUnreachable(ctx context.Context, mirrors []*core.Session, reason string) {
	for _, m := range mirrors {
		_, err := f.hub.updateMirror(ctx, m.ID, func(s *core.Session) bool {
			if s.Remote.Status == mirrorUnreachable && s.Remote.Reason == reason {
				return false
			}
			s.Remote.Status, s.Remote.Reason = mirrorUnreachable, reason
			return true
		})
		if err != nil {
			logMirror("mark mirror unreachable", m, err)
		}
	}
}

// mirrorStatus is a mirror's status from its newest top-level task.
func mirrorStatus(tasks []*core.Task) string {
	if len(tasks) == 0 {
		return mirrorIdle
	}
	for _, t := range tasks {
		if t.State == core.TaskWaitingApproval {
			return mirrorNeedsInput
		}
	}
	for _, t := range tasks {
		if !t.State.Terminal() {
			return mirrorRunning
		}
	}
	switch tasks[len(tasks)-1].State {
	case core.TaskCancelled:
		return mirrorStopped
	case core.TaskFailed:
		return mirrorFailed
	}
	return mirrorIdle
}

// refresh reads a mirrored session's tasks on its host, updates the mirror,
// and delivers a notice for each top-level turn that finished and was not
// announced yet.
func (f *follower) refresh(ctx context.Context, c *client.Client, mirrorID string) {
	m, err := f.hub.srv.Store.GetSession(ctx, mirrorID)
	if err != nil || m.Remote == nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	all, err := c.ListTasks(rctx, map[string]string{"session_id": m.Remote.SessionID})
	if err != nil {
		f.markUnreachable(ctx, []*core.Session{m}, err.Error())
		return
	}
	var top []*core.Task
	for _, t := range all {
		if t.ParentTaskID == "" {
			top = append(top, t)
		}
	}
	sort.SliceStable(top, func(i, j int) bool { return top[i].CreatedAt.Before(top[j].CreatedAt) })
	status := mirrorStatus(top)
	var last *core.Task
	if len(top) > 0 {
		last = top[len(top)-1]
	}
	m, err = f.hub.updateMirror(ctx, mirrorID, func(s *core.Session) bool {
		r := s.Remote
		before := *r
		r.Status, r.Reason = status, ""
		if last != nil {
			r.LastTaskID, r.LastTaskState, r.LastBrief = last.ID, last.State, previewLine(last.Input)
		}
		return r.Status != before.Status || r.Reason != before.Reason || r.LastTaskID != before.LastTaskID ||
			r.LastTaskState != before.LastTaskState || r.LastBrief != before.LastBrief
	})
	if err != nil {
		logMirror("update mirror", &core.Session{ID: mirrorID, Remote: &core.RemoteRef{Host: f.host}}, err)
		return
	}
	for _, t := range top {
		if !t.State.Terminal() || contains(m.Remote.Notified, t.ID) {
			continue
		}
		// Record first, deliver second: a notice is never sent twice, even
		// if two refreshes race.
		claimed := false
		m, err = f.hub.updateMirror(ctx, mirrorID, func(s *core.Session) bool {
			if contains(s.Remote.Notified, t.ID) {
				return false
			}
			s.Remote.Notified = append(s.Remote.Notified, t.ID)
			if n := len(s.Remote.Notified); n > maxNotified {
				s.Remote.Notified = s.Remote.Notified[n-maxNotified:]
			}
			claimed = true
			return true
		})
		if err != nil || !claimed {
			continue
		}
		text := t.Error
		if t.State == core.TaskCompleted {
			if res, rerr := c.Result(rctx, t.ID); rerr == nil {
				text = res.Output
			}
		}
		outcome := strings.ToLower(string(t.State))
		f.hub.srv.executor.notifySpawner(ctx, &core.Task{ID: f.host + ":" + t.ID, SessionID: m.ID}, m, outcome, text)
	}
}

// previewLine is the first line of s, cut to 120 characters with "…".
func previewLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 120 {
		s = string(r[:119]) + "…"
	}
	return s
}
