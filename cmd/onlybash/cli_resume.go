package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/pullrequest"
	"github.com/jymchng/onlybash/internal/termtext"
	"github.com/jymchng/onlybash/internal/tui"
)

func conversationTasks(tasks []*core.Task, inScope func(string) bool) []*core.Task {
	var rows []*core.Task
	seen := map[string]bool{}
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].CreatedAt.After(tasks[j].CreatedAt) })
	for _, t := range tasks {
		if t.Metadata["no_session_persistence"] == "true" {
			continue // its session is gone, or was there before this task
		}
		if t.ParentTaskID != "" || t.SessionID == "" || seen[t.SessionID] || !inScope(t.Metadata["project_dir"]) {
			continue
		}
		rows = append(rows, t)
		seen[t.SessionID] = true
	}
	return rows
}

// The entries are the newest tui.ResumeTail; earlier is how many came
// before them (PRD-049), and fullTranscript fetches them all. With printing
// (-p) nobody can pick one.
func selectConversation(ctx context.Context, c *client.Client, ws string, latest, printing bool, args []string, out io.Writer) (_ *core.Session, _ []map[string]any, earlier int, _ error) {
	return pickConversation(ctx, c, ws, latest, printing, args, nil, out)
}

// pullRequestRows keeps the conversations that worked on pr.
func pullRequestRows(ctx context.Context, c *client.Client, rows []*core.Task, pr *pullrequest.Ref) ([]*core.Task, error) {
	sessions, err := c.ListSessions(ctx, map[string]string{"slim": "true"})
	if err != nil {
		return nil, err
	}
	linked := map[string]bool{}
	for _, s := range sessions {
		linked[s.ID] = slices.ContainsFunc(s.PullRequests, pr.Names)
	}
	return slices.DeleteFunc(rows, func(t *core.Task) bool { return !linked[t.SessionID] }), nil
}

// pickConversation is selectConversation among those that worked on pr, all of
// them when it is nil.
func pickConversation(ctx context.Context, c *client.Client, ws string, latest, printing bool, args []string, pr *pullrequest.Ref, out io.Writer) (_ *core.Session, _ []map[string]any, earlier int, _ error) {
	var id string
	if len(args) == 1 && (strings.HasPrefix(args[0], "ses_") || uuidPattern.MatchString(args[0])) { // --session-id takes UUIDs
		id = args[0]
	} else {
		var err error
		if ws, err = filepath.Abs(ws); err != nil {
			return nil, nil, 0, err
		}
		here := func(dir string) bool { return dir == ws }
		var rows []*core.Task
		var titles map[string]string
		archived, err := c.Archived(ctx)
		if err != nil {
			return nil, nil, 0, err
		}
		skipped := false
		if latest {
			err = c.RecentConversationTasks(ctx, ws, func(tasks []*core.Task) bool {
				rows = slices.DeleteFunc(conversationTasks(tasks, here), func(t *core.Task) bool {
					skipped = skipped || archived[t.SessionID]
					return archived[t.SessionID]
				})
				return len(rows) == 0
			})
		} else {
			var tasks []*core.Task
			tasks, titles, err = c.Conversations(ctx, ws)
			rows = conversationTasks(tasks, here)
		}
		if pr != nil && err == nil {
			if rows, err = pullRequestRows(ctx, c, rows, pr); err == nil && len(rows) == 0 {
				return nil, nil, 0, errs.Errorf("no conversation in %s opened or worked on the pull request #%d (one is linked when it runs a command such as gh pr create)", ws, pr.Number)
			}
		}
		if err != nil {
			return nil, nil, 0, err
		}
		// Without one here the list still leads to those of other folders.
		if len(rows) == 0 && (latest || printing && len(args) == 0 || len(args) == 0 && !(onTerminal(out) && terminalFile(os.Stdin))) {
			if skipped {
				return nil, nil, 0, errs.Errorf("every conversation in %s is archived (choose one with --resume and ctrl+s)", ws)
			}
			return nil, nil, 0, errs.Errorf("no conversations in %s. Those of other folders: onlybash --resume, then ctrl+a", ws)
		}
		if latest {
			id = rows[0].SessionID
		} else {
			picker := &conversationPicker{rows: rows, titles: titles, archived: archived}
			picker.client, picker.dir, picker.out = c, ws, out
			if len(args) == 1 {
				picker.query = args[0]
				fits, trees, err := namedConversations(ctx, c, ws, args[0], rows, titles, archived, !c.Reconnects())
				if err != nil {
					return nil, nil, 0, err
				}
				switch {
				case len(fits) == 1:
					id = fits[0].SessionID
					dir := fits[0].Metadata["project_dir"]
					if !trees || !tui.OpensThere(dir) {
						picker.chosen = id
					} else if printing {
						return nil, nil, 0, errs.Errorf("the conversation %q belongs to %s: run it there", args[0], dir)
					} else {
						return nil, nil, 0, &tui.MovedError{Dir: dir, SessionID: id, Resumed: true, Named: true}
					}
				case len(fits) > 1 && printing:
					ids := make([]string, len(fits))
					for i, t := range fits {
						ids[i] = t.SessionID
					}
					return nil, nil, 0, errs.Errorf("%d conversations have the title %q: name one by its id (%s)", len(fits), args[0], strings.Join(ids, ", "))
				}
				picker.trees = trees
			}
			if picker.chosen == "" && printing {
				if picker.query == "" {
					return nil, nil, 0, errors.New("with -p, --resume needs a session id or a conversation's title (--continue takes the newest)")
				}
				return nil, nil, 0, errs.Errorf("no conversation in %s has the title %q", ws, picker.query)
			}
			if picker.chosen == "" && len(rows) == 0 && !picker.trees && !(onTerminal(out) && terminalFile(os.Stdin)) {
				return nil, nil, 0, errs.Errorf("no conversations in %s. Those of other folders: onlybash --resume, then ctrl+a", ws)
			}
			if picker.chosen == "" {
				if f, ok := termtext.File(out); ok {
					out = f // the picker moves the cursor itself; its View is filtered
				}
				// A signal ends the picker through the context: ctx has SIGINT
				// and SIGTERM, a closed terminal is added here. Bubble Tea's
				// own handler can wait for ever when the context was first
				// (see tui.Run).
				run, stop := signal.NotifyContext(ctx, syscall.SIGHUP)
				_, err := tea.NewProgram(picker, tea.WithContext(run), tea.WithoutSignalHandler(), tea.WithOutput(out)).Run()
				stop()
				if err != nil {
					return nil, nil, 0, err
				}
				if picker.chosen == "" {
					return nil, nil, 0, nil
				}
				switch dir, place := picker.list.Place(); place {
				case tui.PlaceTree:
					return nil, nil, 0, &tui.MovedError{Dir: dir, SessionID: picker.chosen, Resumed: true}
				case tui.PlaceElsewhere:
					say(out, "%s\n", tui.CopyResume(dir, picker.chosen))
					return nil, nil, 0, nil
				}
			}
			id = picker.chosen
		}
	}
	session, err := c.GetSession(ctx, id)
	if err != nil {
		return nil, nil, 0, err
	}
	entries, earlier, err := tui.ResumeEntries(ctx, c, id)
	if client.IsNotFound(err) {
		return session, nil, 0, nil
	} // An idle session has no transcript until its first turn.
	if err != nil {
		return nil, nil, 0, err
	}
	return session, entries, earlier, nil
}

// namedConversations are those called name among rows and in the other
// worktrees of the repository; trees says that one of them is in another
// worktree. Archived ones count only when no other is called so.
func namedConversations(ctx context.Context, c *client.Client, ws, name string, rows []*core.Task, titles map[string]string, archived map[string]bool, remote bool) (fits []*core.Task, trees bool, err error) {
	for _, t := range rows {
		if strings.EqualFold(titles[t.SessionID], name) {
			fits = append(fits, t)
		}
	}
	others, err := tui.NamedInTrees(ctx, c, ws, name, titles, remote)
	if err != nil {
		return nil, false, err
	}
	fits = append(fits, conversationTasks(others, func(string) bool { return true })...)
	if shown := slices.DeleteFunc(slices.Clone(fits), func(t *core.Task) bool { return archived[t.SessionID] }); len(shown) > 0 {
		fits = shown
	}
	for _, t := range fits {
		trees = trees || t.Metadata["project_dir"] != ws
	}
	return fits, trees, nil
}

// fullTranscript fetches every entry of a session's transcript.
func fullTranscript(ctx context.Context, c *client.Client, id string) ([]map[string]any, error) {
	tr, err := c.Transcript(ctx, id)
	if err != nil {
		return nil, err
	}
	raw, _ := tr["entries"].([]any)
	var entries []map[string]any
	for _, v := range raw {
		if entry, ok := v.(map[string]any); ok {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// conversationPicker is the picker of --resume, a program of its own.
type conversationPicker struct {
	rows   []*core.Task
	titles map[string]string
	query  string
	chosen string

	archived map[string]bool
	trees    bool // list those of all worktrees
	closed   bool // a row was chosen, or none

	client        *client.Client // searches the messages (PRD-077)
	dir           string
	out           io.Writer
	list          *tui.ResumePicker
	width, height int
}

// picker is the list, filtered by query.
//
//go:noinline
func (p *conversationPicker) picker() *tui.ResumePicker {
	if p.list == nil {
		p.list = tui.NewResumePicker(p.client, p.dir, p.rows, p.titles, p.out)
		p.list.Hide(p.archived)
		if p.trees {
			p.list.WithTrees()
		}
	}
	return p.list
}

// filtered is what the picker shows.
func (p *conversationPicker) filtered() []*core.Task {
	if p.query != p.picker().Query() {
		p.picker().SetQuery(p.query)
	}
	var rows []*core.Task
	for _, id := range p.picker().Shown() {
		rows = append(rows, p.rows[slices.IndexFunc(p.rows, func(t *core.Task) bool { return t.SessionID == id })])
	}
	return rows
}

func (p *conversationPicker) Init() tea.Cmd {
	return tea.Batch(p.picker().SetQuery(p.query), p.picker().Start())
}

func (p *conversationPicker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		p.width, p.height = size.Width, size.Height
		return p, nil
	}
	cmd, action := p.picker().Update(msg)
	p.query = p.picker().Query()
	switch action {
	case tui.ResumeChosen:
		p.chosen, p.closed = p.picker().Selected(), true
		return p, tea.Quit
	case tui.ResumeClosed:
		p.closed = true
		return p, tea.Quit
	}
	return p, cmd
}

func (p *conversationPicker) View() string {
	if p.closed { // the last frame stays in the terminal
		return ""
	}
	return termtext.Filter(p.picker().View(p.width, p.height))
}

// resolveAttachment searches across projects, using the same display names as
// the hub. An exact ID wins even if other sessions have similar names.
//
//go:noinline
func resolveAttachment(ctx context.Context, c *client.Client, query string) (*core.Session, error) {
	session, _, err := resolveWithAgent(ctx, c, query)
	return session, err
}

// resolveWithAgent also returns the session's agent, nil when it is not
// listed. Both lists are asked for at once: on another machine each question
// takes a round trip.
func resolveWithAgent(ctx context.Context, c *client.Client, query string) (*core.Session, *core.Agent, error) {
	var agents []*core.Agent
	var agentsErr error
	listed := make(chan struct{})
	go func() {
		defer close(listed)
		agents, agentsErr = c.ListAgents(ctx, client.AgentListFilter{})
	}()
	sessions, err := c.ListSessions(ctx, nil)
	<-listed
	if err != nil {
		return nil, nil, err
	}
	names := make(map[string]string, len(agents))
	byID := make(map[string]*core.Agent, len(agents))
	for _, a := range agents {
		names[a.ID], byID[a.ID] = a.Name, a
	}
	for _, session := range sessions {
		if session.ID == query {
			return session, byID[session.AgentID], nil
		}
	}
	if agentsErr != nil {
		return nil, nil, agentsErr
	}
	at := ""
	if host := c.RemoteHost(); host != "" {
		at = host + ":" // as the person has to write it
	}
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].CreatedAt.After(sessions[j].CreatedAt) })
	var matches []*core.Session
	var labels []string
	for _, s := range sessions {
		label := firstNonEmptyStr(s.Title, names[s.AgentID], s.AgentID)
		if strings.HasPrefix(s.ID, query) || strings.Contains(strings.ToLower(label), strings.ToLower(query)) {
			matches = append(matches, s)
			labels = append(labels, "  "+at+s.ID+"  "+label)
		}
	}
	switch len(matches) {
	case 0:
		if s := renamedOnHost(ctx, c, query, sessions); s != nil {
			return s, byID[s.AgentID], nil
		}
		return nil, nil, errs.Errorf("no session matching %q. Run 'onlybash agents' to list sessions", at+query)
	case 1:
		return matches[0], byID[matches[0].AgentID], nil
	default:
		return nil, nil, errs.Errorf("%d sessions match %q:\n%s\nUse more of the name, or the id.", len(matches), at+query, strings.Join(labels, "\n"))
	}
}

// attachment is what attach shows of a session.
type attachment struct {
	session *core.Session
	agent   *core.Agent
	tasks   []*core.Task
	entries []map[string]any
	earlier int // entries before these (PRD-049)
}

// readAttachment reads what the lists did not say, all at once. ag is the
// session's agent when it is known.
func readAttachment(ctx context.Context, c *client.Client, s *core.Session, ag *core.Agent) (*attachment, error) {
	a := &attachment{session: s, agent: ag}
	reads := []func() error{
		func() (err error) {
			a.tasks, err = c.ListTasks(ctx, map[string]string{"session_id": s.ID})
			return err
		},
		func() (err error) {
			a.entries, a.earlier, err = tui.ResumeEntries(ctx, c, s.ID)
			if client.IsNotFound(err) {
				return nil // an idle session has no transcript until its first turn
			}
			return err
		},
	}
	if ag == nil {
		reads = append(reads, func() (err error) {
			a.agent, err = c.GetAgent(ctx, s.AgentID)
			return err
		})
	}
	errs := make([]error, len(reads))
	var wg sync.WaitGroup
	for i, read := range reads {
		wg.Go(func() { errs[i] = read() })
	}
	wg.Wait()
	return a, errors.Join(errs...)
}

func attachmentLabel(id, name string) string {
	if name == "" {
		return "Session " + id
	}
	return "Session " + id + " · " + name
}

// resumedMode is the permission mode a stored conversation continues in when
// no flag names one; launch is the one a new conversation would start in.
// As in Claude Code, a conversation that is still open (live) keeps its own,
// bypassPermissions is not taken up again, and one picked from the list, or
// continued with -p, starts in launch. Where that would allow more than the
// conversation's own mode, OnlyBash keeps the conversation's.
func resumedMode(was, launch core.PermissionMode, live, fresh, noBypass bool) core.PermissionMode {
	switch {
	case was == "":
		return launch
	case live && was == core.PermBypass && noBypass:
		return core.PermManual // what the settings make of it
	case live:
		return was
	case was == core.PermBypass:
		return launch
	case fresh:
		return core.NarrowPermissionMode(launch, was)
	}
	return was
}
