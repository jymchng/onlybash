package tui

// The agent hub opened by ← on an empty prompt.

import (
	"context"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// Agent hub (← N agents)
//
// Observed in Claude Code (research/claude-code-agent-ux/screenshots/
// cc-22-agents-hub.txt): ← on an empty prompt opens a full-screen session
// manager grouped into "Needs input", "Working" and "Completed", with the
// current session listed first and a prompt that starts a new session.
// OnlyBash builds the same view from the Agent API: top-level tasks grouped by
// session, each session's newest task deciding its group.

// overlayState is the agent hub.
type overlayState struct {
	hubPreferences
	sessions   []hubSession
	sel        int
	err        error
	failed     string // what the last key could not do
	loaded     bool   // the list was read once, so empty means none
	shortcuts  bool
	input      string
	searching  bool
	query      string
	clearArmed time.Time
	cleared    string
	removeID   string
	// notice is a one-line note about the last action (a remote row).
	notice string
	// ctrl+r: the selected row's name is being edited.
	renaming   bool
	renameText string
	// space: the reply box under the list is open for the selected row.
	replying  bool
	replyText string
}

// hubSession is one conversation in the hub.
type hubSession struct {
	SessionID  string
	Directory  string
	AgentID    string
	Model      string
	Provider   string
	Name       string
	TaskID     string // newest top-level task in the session
	State      core.TaskState
	Brief      string
	Started    time.Time
	Finished   time.Time
	Background bool
	Pinned     bool
	Current    bool
	Tasks      int
	Title      string // the session's own name (ctrl+r)
	Error      string // why the newest task failed
	SpawnedBy  string // the session that started this one with spawn_session
	// Host is the remote host a mirrored session runs on (PRD-012);
	// RemoteID is its id there. Unreachable: the host is not answering,
	// and Reason says why.
	Host        string
	RemoteID    string
	Unreachable bool
	Reason      string
	// FromHost: on the host, the machine whose run started this session.
	FromHost string
}

//go:noinline
func (h hubSession) group() string {
	switch {
	case h.State == core.TaskWaitingApproval:
		return "needs"
	case h.State == "" || (h.Background || h.Current) && h.State.Terminal():
		return "needs" // the operator's own idle session awaits input
	case !h.State.Terminal():
		return "working"
	}
	return "completed"
}

// agentHubLoadedMsg carries the hub's sessions and the agent names the fetch
// resolved (the model folds them into its cache).
type agentHubLoadedMsg struct {
	sessions []hubSession
	names    map[string]string
	err      error
	refresh  bool
}

// hubTaskFilter asks for exactly what the hub draws: top-level tasks, the
// newest one per session, in scope. An older server ignores the parameters and
// returns everything, which groupHubSessions still handles.
func hubTaskFilter(directory string) map[string]string {
	f := map[string]string{"roots": "true", "latest_per_session": "true", "slim": "true"}
	if directory != "" {
		f["project_dir"] = directory
	}
	return f
}

// hubSessionFilter narrows the session list to the hub's directory.
func hubSessionFilter(directory string) map[string]string {
	f := map[string]string{"slim": "true"}
	if directory != "" {
		f["project_dir"] = directory
	}
	return f
}

// fetchHubSessions returns the hub's rows: the newest top-level task of each
// session and the session list, fetched at once. known is the set of agent ids
// the model already has names for; only the others are looked up, and the new
// names come back for the model to cache.
func fetchHubSessions(ctx context.Context, c *client.Client, current string, known map[string]bool, directory string) ([]hubSession, map[string]string, error) {
	var tasks []*core.Task
	var sessions []*core.Session
	var taskErr, sessionErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		tasks, taskErr = c.ListTasks(ctx, hubTaskFilter(directory))
	}()
	go func() {
		defer wg.Done()
		sessions, sessionErr = c.ListSessions(ctx, hubSessionFilter(directory))
	}()
	wg.Wait()
	if taskErr != nil {
		return nil, nil, taskErr
	}
	if sessionErr != nil {
		// The tasks still make the hub, as before.
		sessions = nil
	}
	out := groupHubSessions(tasks, sessions, current, directory)
	names := lookupAgentNames(ctx, c, unknownAgentIDs(out, known))
	for i := range out {
		if out[i].Host != "" {
			continue // a remote row's agent lives on the host
		}
		if name := names[out[i].AgentID]; name != "" {
			out[i].Name = name
		}
	}
	return out, names, nil
}

// groupHubSessions builds the hub rows from a task and session list, newest
// sessions first. It is the hub's display logic: fetchHubSessions feeds it the
// narrow lists, and a server that ignores the filters feeds it everything, in
// which case the checks below do the work as they always did.
func groupHubSessions(tasks []*core.Task, sessions []*core.Session, current, directory string) []hubSession {
	bySession := map[string]*hubSession{}
	var order []string
	for _, t := range tasks {
		if directory != "" && t.Metadata["project_dir"] != directory && !strings.HasPrefix(t.Metadata["project_dir"], strings.TrimSuffix(directory, string(filepath.Separator))+string(filepath.Separator)) {
			continue
		}
		if t.ParentTaskID != "" || t.SessionID == "" {
			continue // subagents live in the panel, not the hub
		}
		h, ok := bySession[t.SessionID]
		if !ok {
			h = &hubSession{SessionID: t.SessionID, AgentID: t.AgentID, Current: t.SessionID == current}
			bySession[t.SessionID] = h
			order = append(order, t.SessionID)
		}
		h.Tasks++
		h.Directory = t.Metadata["project_dir"]
		// ListTasks is oldest-first, so the last task seen is the newest.
		h.TaskID, h.State, h.Brief, h.Error = t.ID, t.State, previewOneLine(typedPrompt(t.Input)), t.Error
		if t.Metadata[core.MetaWorkflowRunID] != "" {
			h.Brief = phaseTaskBrief(t.Metadata)
		}
		h.Started = t.CreatedAt
		if t.StartedAt != nil {
			h.Started = *t.StartedAt
		}
		h.Finished = time.Time{}
		if t.FinishedAt != nil {
			h.Finished = *t.FinishedAt
		}
	}
	titles, spawnedBy, fromHost := map[string]string{}, map[string]string{}, map[string]string{}
	for _, s := range sessions {
		titles[s.ID] = s.Title
		if s.Remote != nil {
			// A session on another host: its state is the mirror's,
			// as the host last reported it.
			if s.SpawnedBy != nil {
				spawnedBy[s.ID] = s.SpawnedBy.SessionID
			}
			if h := mirrorHubSession(s, current); directory == "" || h.Directory == directory || h.Background {
				bySession[s.ID] = &h
				order = append(order, s.ID)
			}
			continue
		}
		if s.SpawnedBy != nil {
			spawnedBy[s.ID] = s.SpawnedBy.SessionID
			if s.SpawnedBy.Host != "" {
				fromHost[s.ID] = s.SpawnedBy.Host
			}
		}
		if h := bySession[s.ID]; h != nil {
			h.Background, h.Pinned = s.Background, s.Pinned
			h.Model, h.Provider = s.Model, s.Provider
			continue
		}
		// A session with no top-level task in this directory is still a
		// conversation the operator can open: named ones (ctrl+r, --name)
		// and background ones are listed, so every session is reachable
		// from the hub rather than only those that ran here.
		inScope := directory == "" || s.Workspace == directory ||
			strings.HasPrefix(s.Workspace, strings.TrimSuffix(directory, string(filepath.Separator))+string(filepath.Separator))
		if s.Background || (s.Title != "" && inScope) {
			bySession[s.ID] = &hubSession{SessionID: s.ID, AgentID: s.AgentID, Pinned: s.Pinned, Directory: s.Workspace, Model: s.Model, Provider: s.Provider, Current: s.ID == current, Started: s.CreatedAt}
			order = append(order, s.ID)
		}
	}
	out := make([]hubSession, 0, len(order))
	for i := len(order) - 1; i >= 0; i-- { // newest sessions first
		h := bySession[order[i]]
		h.Title = titles[h.SessionID]
		if h.Host != "" {
			if from, ok := spawnedBy[h.SessionID]; ok {
				h.SpawnedBy = "spawned"
				if t := titles[from]; t != "" {
					h.SpawnedBy = t
				}
			}
			out = append(out, *h)
			continue
		}
		if host := fromHost[h.SessionID]; host != "" {
			h.FromHost = host
		} else if from := spawnedBy[h.SessionID]; from != "" {
			// Named by the spawner's title when it has one; an untitled
			// spawner's id says nothing to a person.
			h.SpawnedBy = "spawned"
			if t := titles[from]; t != "" {
				h.SpawnedBy = t
			}
		}
		out = append(out, *h)
	}
	if current == "" {
		// No turn yet: the operator's session still exists as a row.
		out = append([]hubSession{{Current: true}}, out...)
	}
	return out
}

// unknownAgentIDs lists the agent ids of rows the name cache does not know,
// each once. Remote rows are skipped: their agent lives on the host.
func unknownAgentIDs(rows []hubSession, known map[string]bool) []string {
	seen := map[string]bool{}
	var ids []string
	for _, h := range rows {
		if h.Host != "" || h.AgentID == "" || known[h.AgentID] || seen[h.AgentID] {
			continue
		}
		seen[h.AgentID] = true
		ids = append(ids, h.AgentID)
	}
	return ids
}

// hubNameWorkers bounds the concurrent agent lookups of one hub refresh.
const hubNameWorkers = 4

// lookupAgentNames resolves agent ids to names a few at a time. A failed
// lookup is left out, so a later refresh retries it.
func lookupAgentNames(ctx context.Context, c *client.Client, ids []string) map[string]string {
	names := make(map[string]string, len(ids))
	if c == nil || len(ids) == 0 {
		return names
	}
	type found struct{ id, name string }
	jobs := make(chan string)
	results := make(chan found, len(ids))
	var wg sync.WaitGroup
	for i := 0; i < min(hubNameWorkers, len(ids)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				if ag, err := c.GetAgent(ctx, id); err == nil {
					results <- found{id, ag.Name}
				}
			}
		}()
	}
	for _, id := range ids {
		jobs <- id
	}
	close(jobs)
	wg.Wait()
	close(results)
	for r := range results {
		names[r.id] = r.name
	}
	return names
}

// mirrorHubSession is the hub row of a session on another host.
func mirrorHubSession(s *core.Session, current string) hubSession {
	r := s.Remote
	h := hubSession{SessionID: s.ID, AgentID: s.AgentID, Directory: r.ProjectDir, Model: s.Model, Provider: s.Provider,
		Background: s.Background, Pinned: s.Pinned, Current: s.ID == current, Started: s.CreatedAt, Title: s.Title,
		Host: r.Host, RemoteID: r.SessionID, State: r.LastTaskState, Brief: previewOneLine(r.LastBrief),
		Unreachable: r.Status == "unreachable", Reason: r.Reason, Tasks: 1}
	if r.LastTaskID != "" {
		h.TaskID = r.Host + ":" + r.LastTaskID
	}
	switch r.Status {
	case "needs_input":
		h.State = core.TaskWaitingApproval
	case "running":
		if h.State == "" || h.State.Terminal() {
			h.State = core.TaskRunning
		}
	}
	// The time is that of the last turn, as on the host. A host that has not
	// been heard since an update says no times yet.
	if !r.LastStarted.IsZero() {
		h.Started = r.LastStarted
	}
	if h.State.Terminal() {
		if h.Finished = r.LastFinished; h.Finished.IsZero() {
			h.Finished = r.UpdatedAt
		}
	}
	return h
}

// liveRemoteCount is how many live sessions run on other hosts, and the
// host when they all share one.
func liveRemoteCount(sessions []hubSession) (int, string) {
	n, host := 0, ""
	for _, h := range sessions {
		if h.Host == "" || h.Current || h.group() == "completed" {
			continue
		}
		if n == 0 {
			host = h.Host
		} else if host != h.Host {
			host = ""
		}
		n++
	}
	return n, host
}

// openAgentHub opens the hub and loads it. The overlay exists before the
// fetch starts, so the open path is the one load that does not need a visible
// hub.
func (m *model) openAgentHub() tea.Cmd {
	if m.overlay == nil {
		m.overlay = &overlayState{hubPreferences: m.hubPreferences}
	}
	return m.loadHub(false)
}

// loadHub fetches the hub's rows. A closed hub costs nothing, and a refresh
// while one fetch is in flight is dropped (the next notification or tick
// picks up the state).
//
//go:noinline
func (m *model) loadHub(refresh bool) tea.Cmd {
	c := m.opts.Client
	if c == nil || m.overlay == nil || m.hubLoading {
		return nil
	}
	m.hubLoading = true
	current := m.sessionID
	// Only the ids cross into the fetch: the names stay in the model.
	known := make(map[string]bool, len(m.agentNames))
	for id := range m.agentNames {
		known[id] = true
	}
	directory := m.opts.HubDirectory
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		sessions, names, err := fetchHubSessions(ctx, c, current, known, directory)
		if m.opts.AgentHub && len(sessions) > 0 && sessions[0].SessionID == "" {
			sessions = sessions[1:]
		}
		return agentHubLoadedMsg{sessions: sessions, names: names, err: err, refresh: refresh}
	}
}

// hubOrder lists sessions in display order: Needs input, Working, Completed.
func hubOrder(sessions []hubSession) (needs, working, completed []int) {
	for i, h := range sessions {
		switch h.group() {
		case "needs":
			needs = append(needs, i)
		case "working":
			working = append(working, i)
		default:
			completed = append(completed, i)
		}
	}
	// The current session leads its group.
	for k, i := range needs {
		if sessions[i].Current && k > 0 {
			needs[0], needs[k] = needs[k], needs[0]
		}
	}
	return
}

type hubPreferences struct {
	projects bool
	// pinned is what was chosen here; the other pins are the sessions' own.
	pinned, removed map[string]bool
}

func (p *hubPreferences) isPinned(h hubSession) bool {
	if on, chosen := p.pinned[h.SessionID]; chosen {
		return on
	}
	return h.Pinned
}

// pinSession stores a pin, which also keeps the session from being deleted
// for its age.
func (m *model) pinSession(id string, on bool) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := c.PinSession(ctx, id, on); err != nil {
			return agentActionMsg{key: id, what: "pin", err: err}
		}
		return nil
	}
}

type hubGroup struct {
	name string
	rows []int
}

func (o *overlayState) groups() []hubGroup {
	n, w, c := hubOrder(o.sessions)
	var groups []hubGroup
	positions := map[string]int{}
	query := strings.ToLower(strings.TrimSpace(o.query))
	for _, i := range append(append(n, w...), c...) {
		h := o.sessions[i]
		if o.removed[h.SessionID] || (o.searching && !strings.Contains(strings.ToLower(h.Name+" "+h.Title+" "+h.Brief+" "+h.Directory+" "+h.SessionID), query)) {
			continue
		}
		name := i18n.Mark("Completed")
		switch {
		case o.isPinned(h):
			name = i18n.Mark("Pinned")
		case o.projects:
			name = h.Directory
			if name == "" {
				name = i18n.Mark("Other sessions")
			}
		case h.group() == "needs":
			name = i18n.Mark("Needs input")
		case h.group() == "working":
			name = i18n.Mark("Working")
		}
		pos, exists := positions[name]
		if !exists {
			pos = len(groups)
			positions[name] = pos
			groups = append(groups, hubGroup{name: name})
		}
		groups[pos].rows = append(groups[pos].rows, i)
	}
	if pos := positions["Pinned"]; pos > 0 {
		pinned := groups[pos]
		copy(groups[1:pos+1], groups[:pos])
		groups[0] = pinned
	}
	return groups
}

//go:noinline
func (o *overlayState) flat() []int {
	var flat []int
	for _, g := range o.groups() {
		flat = append(flat, g.rows...)
	}
	return flat
}

func (o *overlayState) selectSession(id string) {
	flat := o.flat()
	for pos, i := range flat {
		if o.sessions[i].SessionID == id {
			o.sel = pos
			return
		}
	}
	o.sel = max(0, min(o.sel, len(flat)-1))
}

// liveSessionCount is the `← N agents` badge: sessions at work or awaiting a
// decision, other than the operator's own.
func liveSessionCount(sessions []hubSession) int {
	n := 0
	for _, h := range sessions {
		if !h.Current && h.group() != "completed" {
			n++
		}
	}
	return n
}

// handleHubKey drives the hub. Typing fills its new-session prompt.
func (m *model) handleHubKey(msg tea.KeyMsg) tea.Cmd {
	o := m.overlay
	key := msg.String()
	if key == "ctrl+c" {
		o.input, o.query, o.replyText, o.renameText = "", "", "", ""
		o.searching, o.replying, o.renaming, o.shortcuts = false, false, false, false
		o.clearArmed = time.Time{}
		o.removeID = ""
		return m.confirmExit(false)
	}
	m.exitArmed = time.Time{}
	o.notice, o.failed = "", ""
	if key != "esc" {
		o.clearArmed = time.Time{}
	}
	if key != "ctrl+x" && o.removeID != "" {
		o.removeID = ""
		if key == "esc" {
			return nil
		}
	}
	if o.shortcuts && key != "?" {
		o.shortcuts = false
		if key == "esc" {
			return nil
		}
	}
	flat := o.flat()
	if o.renaming {
		return m.handleHubRename(msg, flat)
	}
	if o.replying {
		if cmd, done := m.handleHubReply(msg, flat); done {
			return cmd
		}
	}
	if o.searching {
		switch {
		case key == "esc" || key == "ctrl+f":
			o.searching = false
			o.query = ""
			o.sel = 0
			return nil
		case key == "backspace":
			r := []rune(o.query)
			if len(r) > 0 {
				o.query = string(r[:len(r)-1])
			}
			o.sel = 0
			return nil
		case msg.Type == tea.KeyRunes && !msg.Alt || key == " ":
			if key == " " {
				o.query += key
			} else {
				o.query += typedLine(msg.Runes) // key has brackets around a paste
			}
			o.sel = 0
			return nil
		}
	}
	if msg.Alt && len(msg.Runes) == 1 && msg.Runes[0] >= '1' && msg.Runes[0] <= '9' {
		i := int(msg.Runes[0] - '1')
		if i >= len(flat) {
			return nil
		}
		o.sel = i
		key = "right"
	}
	switch key {
	case "ctrl+f":
		o.searching = true
		o.query = ""
		o.sel = 0
	case "ctrl+s", "ctrl+t":
		var id string
		if o.sel < len(flat) {
			id = o.sessions[flat[o.sel]].SessionID
		}
		if key == "ctrl+s" {
			o.projects = !o.projects
		} else if id != "" {
			if o.pinned == nil {
				o.pinned = map[string]bool{}
			}
			o.pinned[id] = !o.isPinned(o.sessions[flat[o.sel]])
			o.selectSession(id)
			return m.pinSession(id, o.pinned[id])
		}
		o.selectSession(id)
	case "alt+up", "alt+down":
		start, prev := 0, 0
		for _, g := range o.groups() {
			end := start + len(g.rows)
			if o.sel < end {
				if key == "alt+down" && end < len(flat) {
					o.sel = end
				} else if key == "alt+up" {
					o.sel = prev
				}
				break
			}
			prev, start = start, end
		}
	case "ctrl+j":
		o.input += "\n"
	case "ctrl+y":
		if o.input == "" {
			o.input, o.cleared = o.cleared, ""
		}
	case "ctrl+r":
		if o.sel < len(flat) && o.input == "" {
			h := o.sessions[flat[o.sel]]
			if h.SessionID != "" || h.Current {
				o.renaming, o.renameText = true, hubDisplayName(h)
				if h.Current { // no name yet: "current session" is not one
					o.renameText = termtext.Printable(h.Title)
				}
			}
		}
		return nil
	case " ":
		if o.input == "" && o.sel < len(flat) {
			o.replying, o.replyText = !o.replying, ""
			return nil
		}
		o.input += " " // typing a new session's task
	case "esc":
		if o.input != "" {
			if time.Since(o.clearArmed) > exitWindow {
				o.clearArmed = time.Now()
				return tea.Tick(exitWindow, func(time.Time) tea.Msg { return hubRedrawMsg{} })
			}
			o.clearArmed = time.Time{}
			o.cleared = o.input
			o.input = ""
			return nil
		}
		if m.opts.AgentHub {
			return tea.Quit
		}
		m.hubPreferences = o.hubPreferences
		m.overlay = nil
	case "?":
		if o.input == "" {
			o.shortcuts = !o.shortcuts
			return nil
		}
		o.input += "?"
	case "up":
		if o.sel > 0 {
			o.sel--
		}
	case "down":
		if o.sel < len(flat)-1 {
			o.sel++
		}
	case "backspace":
		if r := []rune(o.input); len(r) > 0 {
			o.input = string(r[:len(r)-1])
		}
	case "ctrl+x":
		if o.sel < len(flat) {
			h := o.sessions[flat[o.sel]]
			if h.SessionID == "" || h.Current {
				return nil
			}
			if h.Host != "" {
				// A session on another host: the first press stops its
				// turn there, the second forgets it here; it is not
				// deleted on the host (onlybash rm --on-host does that).
				if o.removeID == h.SessionID {
					if o.removed == nil {
						o.removed = map[string]bool{}
					}
					o.removed[h.SessionID] = true
					o.sel = max(0, min(o.sel, len(flat)-2))
					o.removeID = ""
					o.notice = i18n.F("Removed %s from this machine; it stays on %s (onlybash rm --on-host %s deletes it there)", hubDisplayName(h), h.Host, h.SessionID)
					return m.deleteSession(h.SessionID)
				}
				o.removeID = h.SessionID
				if h.TaskID != "" && !h.State.Terminal() {
					return m.stopRemoteTask(h.Host, strings.TrimPrefix(h.TaskID, h.Host+":"))
				}
				return nil
			}
			if o.removeID == h.SessionID {
				// The second press deletes it on the daemon: tasks, events,
				// subagents and folder, whatever state it is in.
				if o.removed == nil {
					o.removed = map[string]bool{}
				}
				o.removed[h.SessionID] = true
				o.sel = max(0, min(o.sel, len(flat)-2))
				o.removeID = ""
				return m.deleteSession(h.SessionID)
			}
			o.removeID = h.SessionID
			if h.TaskID != "" && !h.State.Terminal() {
				return m.stopTask(h.TaskID)
			}
		}
	case "right", "enter":
		if key == "right" && o.input != "" && !o.searching {
			return nil
		}
		if !o.searching && strings.TrimSpace(o.input) != "" {
			text, again := m.cleanHubText(o.input)
			if again {
				o.input = text
				return nil
			}
			o.input = ""
			return m.startHubSession(text)
		}
		if o.sel >= len(flat) {
			return nil
		}
		h := o.sessions[flat[o.sel]]
		m.hubPreferences = o.hubPreferences
		m.overlay = nil
		if h.Current {
			m.viewMain()
			return nil
		}
		if h.Host != "" {
			// Its transcript lives on the host: the CLI attaches through
			// the daemon's proxy.
			m.overlay = o
			o.notice = i18n.F("%s runs on %s: open it with  onlybash attach %s:%s", hubDisplayName(h), h.Host, h.Host, h.RemoteID)
			return nil
		}
		e := subagentEntry{
			Directory: h.Directory, HubSession: true, TaskID: h.TaskID, AgentID: h.AgentID, Name: hubDisplayName(h), Title: h.Title, SessionID: h.SessionID,
			Model: h.Model, Provider: h.Provider,
			Brief: h.Brief, State: h.State, Started: h.Started, Finished: h.Finished, Error: h.Error,
		}
		if e.Name == "" {
			e.Name = h.AgentID
		}
		return m.viewAgent(e)
	default:
		switch {
		case msg.Type == tea.KeyRunes:
			o.input += normalizePaste(string(msg.Runes))
		case msg.Type == tea.KeySpace:
			o.input += " " // a space key may or may not carry its rune
		}
	}
	return nil
}

// stopTask cancels a task by id (hub ctrl+x).
func (m *model) stopTask(taskID string) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := c.CancelTask(ctx, taskID); err != nil {
			return agentActionMsg{key: taskID, what: "stop", err: err}
		}
		return hubRefreshMsg{}
	}
}

// stopRemoteTask cancels a turn on another host through the daemon's
// proxy (hub ctrl+x on a remote row).
func (m *model) stopRemoteTask(host, taskID string) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	pc := c.Rebase("/v1/remote/hosts/" + url.PathEscape(host))
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := pc.CancelTask(ctx, taskID); err != nil && !client.IsConflict(err) {
			return agentActionMsg{key: taskID, what: "stop", err: err}
		}
		return hubRefreshMsg{}
	}
}

// deleteSession deletes a session on the daemon (hub ctrl+x twice).
func (m *model) deleteSession(sessionID string) tea.Cmd {
	c := m.opts.Client
	if c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := c.DeleteSession(ctx, sessionID); err != nil && !client.IsNotFound(err) {
			return agentActionMsg{key: sessionID, what: "delete", err: err}
		}
		return hubRefreshMsg{}
	}
}

// hubRefreshMsg asks for a hub reload.
type hubRefreshMsg struct{}
type hubRedrawMsg struct{}

// startHubSession starts a task in a fresh session of the current agent,
// like the reference's "describe a task for a new session".
func (m *model) startHubSession(text string) tea.Cmd {
	c := m.opts.Client
	if c == nil || m.opts.AgentID == "" {
		return nil
	}
	agentID, execution, meta := m.opts.AgentID, m.opts.turnExecution(), taskMetadata(&m.opts)
	if meta == nil {
		meta = map[string]string{}
	}
	m.askTitle("", meta)
	delete(meta, "skip_critical_rm") // a session in the background asks (PRD-075)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := c.SubmitTask(ctx, agentID, client.TaskSubmit{
			Input: text, Execution: &execution, Metadata: meta,
		}, ""); err != nil {
			return agentActionMsg{what: "start", err: err}
		}
		return hubRefreshMsg{}
	}
}

// renderAgentHub renders the full-screen hub.
func (m *model) renderAgentHub(width, height int) string {
	st := m.styles
	o := m.overlay
	if width <= 0 {
		width = 80
	}
	now := time.Now()
	needs, _, _ := hubOrder(o.sessions)
	flat := o.flat()
	selIdx := -1
	if o.sel < len(flat) {
		selIdx = flat[o.sel]
	}
	// As in the captured reference (cc-22-agents-hub.ansi): the selection is
	// blue, the session star and the mode yellow; everything secondary is dim.
	selStyle, starStyle := st.goal, st.yellow

	var b textBuilder
	// Header: wordmark, what new sessions get, what waits.
	ws := m.opts.Workspace
	info := []string{
		st.bold.Render("OnlyBash") + " " + st.dim.Render(versionLabel(m.opts.Version)),
		st.dim.Render(i18n.F("New sessions: %s · %s", m.opts.Model, ws)),
		st.dim.Render(i18n.F("%d awaiting input", len(needs))),
	}
	for i, line := range logoLines {
		right := fitWidth(info[i], width-logoColumn)
		b.WriteString(st.accent.Render(padLogo(line)) + right + "\n")
	}
	b.WriteString("\n")
	hint := i18n.T("Your session moved to the background · enter/→ to open · esc to return · ctrl+c twice to exit")
	if m.opts.AgentHub {
		hint = i18n.T("Enter/→ to open · type a task to start a session · esc to exit")
	}
	b.WriteString("  " + st.dim.Render(fitWidth(hint, width-2)) + "\n")
	if o.err != nil {
		b.WriteString(errorRows(st, "✗ "+m.errText(o.err, ""), width))
	}
	if o.failed != "" {
		b.WriteString(errorRows(st, "✗ "+o.failed, width))
	}
	if o.notice != "" {
		b.WriteString("  " + st.yellow.Render(fitWidth(o.notice, width-2)) + "\n")
	}

	row := func(i int) string {
		h := o.sessions[i]
		glyph, name := "◯", h.Name
		switch {
		case h.Current:
			glyph, name = starStyle.Render("✻"), i18n.T("current session")
		case h.Unreachable:
			glyph = st.yellow.Render("⚠") // the host is not answering
		case h.State == core.TaskWaitingApproval:
			glyph = starStyle.Render("?")
		case h.State == core.TaskCompleted:
			glyph = st.green.Render("✔")
		case h.State == core.TaskFailed:
			glyph = st.red.Render("✗")
		case h.State == core.TaskCancelled:
			glyph = st.yellow.Render("■")
		}
		if !h.Current || h.Title != "" {
			name = hubDisplayName(h)
		}
		if i == selIdx && o.renaming {
			name = o.renameText + "█"
		}
		brief := h.Brief
		if h.Current && brief == "" {
			brief = filepathBase(ws)
		}
		if h.Unreachable {
			if h.Reason == "" {
				brief = i18n.F("unreachable · %s", h.Brief)
			} else {
				brief = i18n.F("unreachable: %s · %s", h.Reason, h.Brief)
			}
		}
		if h.SpawnedBy != "" {
			// A session another session started with spawn_session.
			brief = "↳ " + h.SpawnedBy + " · " + brief
		} else if h.FromHost != "" {
			// On the host: a run on another machine started it.
			brief = "↳ " + i18n.F("from %s", h.FromHost) + " · " + brief
		}
		var age string
		if !h.Started.IsZero() {
			end := now
			if !h.Finished.IsZero() && h.State.Terminal() {
				end = h.Finished
			}
			age = shortDuration(end.Sub(h.Started))
		}
		// "❯ ✻ name  brief ……… age", the age flush right.
		fixed := 2 + 2 + lipgloss.Width(name) + 2 + lipgloss.Width(age) + 1
		if h.Host != "" {
			fixed += 2 + lipgloss.Width(h.Host)
		}
		brief = fitWidth(brief, max(0, width-fixed))
		gap := max(1, width-fixed-lipgloss.Width(brief)+1)
		pointer, nameText := "  ", st.bold.Render(name)
		if i == selIdx {
			pointer = selStyle.Render("❯") + " "
			nameText = selStyle.lipgloss().Bold(true).Render(name)
		}
		if h.Host != "" {
			// The host badge: the session runs there, not here.
			nameText += " " + st.dim.Render("@"+h.Host)
		}
		return st.hit(hitEnter, slices.Index(flat, i), i == selIdx) + pointer + glyph + " " + nameText + "  " + st.dim.Render(brief) + strings.Repeat(" ", gap) + st.dim.Render(age) + "\n"
	}
	groups := o.groups()
	if len(groups) == 0 {
		if o.searching {
			b.WriteString("\n  " + i18n.F("No sessions match %q", o.query) + "\n")
		} else if !o.loaded && m.opts.Client != nil {
			if o.err == nil {
				b.WriteString("\n  " + st.dim.Render(i18n.T("Loading sessions…")) + "\n")
			}
		} else {
			b.WriteString("\n  " + i18n.T("Needs input") + "\n  " + i18n.T("Sessions that have a question or need your decision land here") +
				"\n\n  " + i18n.T("Working") + "\n  " + i18n.T("Sessions at work, even after you exit") +
				"\n\n  " + i18n.T("Completed") + "\n  " + i18n.T("Finished sessions wait here for you to review") + "\n")
		}
	}
	for _, g := range groups {
		b.WriteString("\n  " + st.bold.Render(i18n.Look(g.name)) + "\n")
		for _, i := range g.rows {
			b.WriteString(row(i))
		}
	}

	// Bottom: what the hub is for, the new-session prompt, then the footer
	// or the shortcut sheet.
	var bottom textBuilder
	about := i18n.T("A different way to work with OnlyBash: hand off a bigger task than you would chat through, and OnlyBash organizes it in the sections above so you know when it needs you.")
	if len(flat) == 0 && !o.searching && o.input == "" {
		for _, l := range strings.Split(wrap(about, width-4), "\n") {
			bottom.WriteString("  " + st.dim.Render(l) + "\n")
		}
		bottom.WriteString("\n")
	}
	if o.replying && selIdx >= 0 {
		bottom.WriteString(m.renderHubReply(o.sessions[selIdx], width, now))
	}
	rule := st.dim.Render(strings.Repeat("─", width))
	bottom.WriteString(rule + "\n")
	// The reply box or the rename field has the cursor: one cursor on screen.
	inputBlurred := o.replying || o.renaming
	if o.searching {
		bottom.WriteString("⌕ n:" + o.query + "\n")
	} else if o.input == "" {
		placeholder := i18n.T("describe a task for a new session")
		_, n := utf8.DecodeRuneInString(placeholder)
		cursor := lipgloss.NewStyle().Reverse(true).Render(placeholder[:n])
		if st.plain || inputBlurred {
			cursor = st.dim.Render(placeholder[:n])
		}
		bottom.WriteString(st.dim.Render("❯ ") + cursor + st.dim.Render(placeholder[n:]) + "\n")
	} else if inputBlurred {
		bottom.WriteString(st.dim.Render("❯ ") + shownLines(o.input) + "\n")
	} else {
		bottom.WriteString(selStyle.Render("❯ ") + shownLines(o.input) + lipgloss.NewStyle().Reverse(!st.plain).Render(" ") + "\n")
	}
	bottom.WriteString(rule + "\n")
	if !m.exitArmed.IsZero() {
		bottom.WriteString("  " + st.yellow.Render(m.exitHint()) + "\n")
	} else if !o.clearArmed.IsZero() && time.Since(o.clearArmed) < exitWindow {
		bottom.WriteString("  " + i18n.T("esc again to clear") + "\n")
	} else if o.removeID != "" {
		bottom.WriteString("  " + i18n.T("ctrl+x again to remove") + "\n")
	} else if o.searching {
		bottom.WriteString("  " + i18n.T("enter to open · esc to clear") + "\n")
	} else if o.shortcuts {
		cols := [][3]string{
			{i18n.T("ctrl+r to rename"), i18n.T("ctrl+s to switch views"), i18n.T("ctrl+t to pin to top")},
			{i18n.T("ctrl+f to find"), i18n.T("ctrl+j to add a line"), i18n.T("alt+1…9 to open")},
			{i18n.T("alt+↑/↓ to jump groups"), i18n.T("ctrl+x to stop/remove"), i18n.T("? to close")},
		}
		for _, c := range cols {
			line := "  " + padCells(c[0], 26) + padCells(c[1], 26) + c[2]
			bottom.WriteString(st.dim.Render(strings.TrimRight(line, " ")) + "\n")
		}
	} else if o.renaming {
		bottom.WriteString("  " + st.dim.Render(i18n.T("enter to save · esc to cancel")) + "\n")
	} else if o.replying {
		if o.replyText != "" {
			bottom.WriteString("  " + st.dim.Render(i18n.T("enter to send · esc to close · ctrl+x to stop")) + "\n")
		} else {
			bottom.WriteString("  " + st.dim.Render(i18n.T("enter to open · space to close · ctrl+x to stop")) + "\n")
		}
	} else if o.input != "" {
		bottom.WriteString("  " + i18n.T("enter to create · esc twice to clear · ctrl+f to find") + "\n")
	} else if o.cleared != "" {
		bottom.WriteString("  " + i18n.T("Cleared · ctrl+y to restore") + "\n")
	} else {
		hint := i18n.T(" · ? for shortcuts")
		if selIdx >= 0 {
			hint = i18n.T(" · enter to open · space to reply · ctrl+x to stop/remove · ? for shortcuts")
		}
		bottom.WriteString("  " + st.dim.Render(m.opts.Model+hint) + "\n")
	}
	// What wraps in a narrow window takes its rows from the list.
	top, below := layoutText(b.String(), width), layoutText(bottom.String(), width)
	available := max(1, height-strings.Count(below, "\n"))
	lines := strings.Split(strings.TrimSuffix(top, "\n"), "\n")
	if len(lines) > available && height > 0 {
		end := available
		for i, line := range lines {
			if strings.HasPrefix(stripANSI(line), "❯ ") {
				end = max(end, i+1)
				break
			}
		}
		top = strings.Join(lines[end-available:end], "\n") + "\n"
	}
	pad := height - strings.Count(top, "\n") - strings.Count(below, "\n")
	if pad < 0 {
		pad = 0
	}
	return top + strings.Repeat("\n", pad) + below
}

// filepathBase returns the last path element ("" stays "").
func filepathBase(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

// hubDisplayName is a row's name: the session's title, else its agent's.
func hubDisplayName(h hubSession) string {
	switch {
	case h.Title != "":
		return termtext.Printable(h.Title)
	case h.Name != "":
		return termtext.Printable(h.Name)
	case h.Current:
		return i18n.T("current session")
	}
	return h.AgentID
}

// titleCurrentRow gives the row of this conversation its name while no
// session exists that could tell it: /rename and ctrl+r work before the first
// message too.
func (m *model) titleCurrentRow(rows []hubSession) {
	for i := range rows {
		if rows[i].Current && rows[i].SessionID == "" {
			rows[i].Title = m.opts.SessionTitle
		}
	}
}

// handleHubRename edits the selected row's name (ctrl+r), as Claude Code:
// enter saves, esc cancels.
func (m *model) handleHubRename(msg tea.KeyMsg, flat []int) tea.Cmd {
	o := m.overlay
	switch msg.String() {
	case "esc":
		o.renaming = false
	case "enter":
		o.renaming = false
		if o.sel >= len(flat) {
			return nil
		}
		h := &o.sessions[flat[o.sel]]
		title := cleanTitle(o.renameText)
		if title == h.Title || title == hubDisplayName(*h) {
			return nil
		}
		h.Title = title // shown at once; the reload confirms it
		c, id := m.opts.Client, h.SessionID
		if h.Current { // the input rule and the terminal follow, as with /rename
			m.opts.SessionTitle, m.titleAuto = title, false
			if id == "" || c == nil {
				m.pendingTitle = title // applied once the session exists
				return nil
			}
		}
		if c == nil {
			return nil
		}
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			if err := c.RenameSession(ctx, id, title); err != nil {
				return agentActionMsg{key: id, what: "rename", err: err}
			}
			return hubRefreshMsg{}
		}
	case "backspace":
		if r := []rune(o.renameText); len(r) > 0 {
			o.renameText = string(r[:len(r)-1])
		}
	case "ctrl+u":
		o.renameText = ""
	default:
		switch msg.Type {
		case tea.KeyRunes:
			o.renameText += typedLine(msg.Runes)
		case tea.KeySpace:
			o.renameText += " "
		}
	}
	return nil
}

// handleHubReply drives the reply box (space). done reports the key was
// used; otherwise the hub handles it (enter to open, ctrl+x, ↑/↓).
func (m *model) handleHubReply(msg tea.KeyMsg, flat []int) (tea.Cmd, bool) {
	o := m.overlay
	key := msg.String()
	switch key {
	case "esc":
		o.replying, o.replyText = false, ""
		return nil, true
	case " ":
		if o.replyText == "" {
			o.replying = false
			return nil, true
		}
		o.replyText += " "
		return nil, true
	case "up", "down":
		o.replyText = ""
		return nil, false
	case "enter":
		if o.replyText == "" {
			o.replying = false
			return nil, false // open the session
		}
		if o.sel >= len(flat) {
			return nil, true
		}
		h := o.sessions[flat[o.sel]]
		text, again := m.cleanHubText(o.replyText)
		if again {
			o.replyText = text
			return nil, true
		}
		o.replyText = ""
		return m.replyToSession(h, text), true
	case "backspace":
		if r := []rune(o.replyText); len(r) > 0 {
			o.replyText = string(r[:len(r)-1])
		}
		return nil, true
	}
	if msg.Type == tea.KeyRunes {
		o.replyText += normalizePaste(string(msg.Runes))
		return nil, true
	}
	return nil, false
}

// replyToSession sends text as the session's next turn without leaving the
// hub.
func (m *model) replyToSession(h hubSession, text string) tea.Cmd {
	if text == "/stop" {
		return m.stopFromHub(&h)
	}
	if h.Current {
		// The operator's own session: the reply is the next turn here.
		m.hubPreferences = m.overlay.hubPreferences
		m.overlay = nil
		m.viewMain()
		if m.running {
			return nil
		}
		m.addPrompt(text)
		m.startTurn()
		return m.submit(text)
	}
	c := m.opts.Client
	if c == nil {
		return nil
	}
	agentID := h.AgentID
	if agentID == "" {
		agentID = m.opts.AgentID
	}
	o := m.opts
	if h.Directory != "" {
		o.Workspace = h.Directory
	}
	if h.Model != "" {
		o.Model = h.Model
	}
	execution, meta, own := o.turnExecution(), taskMetadata(&o), m.ownFlags()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		flags, err := keptBy(ctx, &o, c, h.SessionID, own)
		if err != nil {
			return agentActionMsg{key: h.SessionID, what: "reply", err: err}
		}
		putFlags(meta, flags)
		if _, err := c.SubmitTask(ctx, agentID, client.TaskSubmit{
			Input: text, SessionID: h.SessionID, Execution: &execution, Metadata: meta,
		}, ""); err != nil {
			return agentActionMsg{key: h.SessionID, what: "reply", err: err}
		}
		return hubRefreshMsg{}
	}
}

// renderHubReply is the reply box: the session's latest line, how long it
// has waited, and the reply prompt.
func (m *model) renderHubReply(h hubSession, width int, now time.Time) string {
	st := m.styles
	inner := max(10, width-4)
	line := func(s string) string {
		s = fitWidth(s, inner)
		return st.dim.Render("│") + " " + s + strings.Repeat(" ", max(0, inner-lipgloss.Width(s))) + " " + st.dim.Render("│") + "\n"
	}
	var b textBuilder
	b.WriteString(st.dim.Render("╭"+strings.Repeat("─", inner+2)+"╮") + "\n")
	brief := h.Brief
	if brief == "" {
		brief = i18n.T("send a prompt to start")
	}
	b.WriteString(line(brief))
	if h.State.Terminal() || h.State == "" {
		since := h.Finished
		if since.IsZero() {
			since = h.Started
		}
		if !since.IsZero() {
			b.WriteString(line(st.dim.Render(i18n.F("  waiting %s", shortDuration(now.Sub(since).Round(time.Second))))))
		}
	}
	b.WriteString(line(""))
	if o := m.overlay; o.replyText == "" {
		b.WriteString(line(st.dim.Render("❯ " + i18n.T("reply"))))
	} else {
		b.WriteString(line("❯ " + vimOneLine(o.replyText) + "█"))
	}
	b.WriteString(st.dim.Render("╰"+strings.Repeat("─", inner+2)+"╯") + "\n")
	return b.String()
}
