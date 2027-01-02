package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/termtext"
)

// holdsInput reports whether what is entered waits for what goes on in the
// conversation: a turn, a summary or a ! command, whose output the model reads
// first. So it does while the terminal goes to another session or folder.
func (m *model) holdsInput() bool {
	return (m.running || m.compacting || m.shellRunning || m.moving) && m.viewKey == ""
}

func (m *model) enqueue(text string) {
	m.queued = append(m.queued, text)
	m.input.Reset()
	m.pasteHead, m.pasteTail = nil, nil
	m.menuOpen = false
	m.queuePlaceholder()
}

//go:noinline
func (m *model) queuePlaceholder() {
	m.input.Placeholder = defaultPlaceholder
	if len(m.queued)+len(m.posted) > 0 {
		m.input.Placeholder = i18n.Mark("Press up to edit queued messages")
	}
}

// immediateCommands run at once while a turn is running, as Claude Code's
// "immediate" commands do: they open a panel or picker, show information, or
// change a setting the next turn reads, and none of them starts a turn or
// rewrites the conversation. Everything else (/clear, /compact, /rewind,
// /resume, /branch, /init, skills, prompts) waits in the queue.
var immediateCommands = map[string]bool{
	"/help": true, "/model": true, "/status": true, "/config": true,
	"/usage": true, "/context": true, "/effort": true,
	"/hooks": true, "/mcp": true, "/memory": true, "/skills": true, "/skill-doctor": true, "/plugin": true, "/tasks": true, "/workflows": true,
	"/reload-plugins": true,
	"/doctor":         true, "/import": true, "/keybindings": true, "/terminal-setup": true, "/statusline": true,
	"/changelog": true, "/login": true, "/logout": true,
	"/focus": true, "/theme": true, "/scroll-speed": true, "/color": true, "/permissions": true,
	"/output-style": true,
	"/diff":         true, "/copy": true, "/btw": true,
	"/autocompact": true, "/rename": true, "/export": true,
	"/quit": true, "/exit": true, "/notifications": true,
	// /search only moves the viewport's search, never the conversation.
	"/search": true,
	"/stats":  true, "/list-agents": true, "/stop": true,
	// /background frees the terminal and leaves the turn running.
	"/background": true,
	// /fork and /subtask work beside the turn, with a copy.
	"/fork": true, "/subtask": true,
}

func immediateCommand(name string) bool { return immediateCommands[fullCommandName(name)] }

// sendQueuedNow is Claude Code's "send now" chord (ctrl+x ctrl+s): it
// delivers the queued prompts to the running turn at its next tool boundary,
// without cancelling the turn or the tool it is waiting on. Prompts that can
// go to the turn are posted to the session's inbox (POST /v1/sessions/{id}/messages),
// where the running turn reads them; a foreground shell the turn waits on is
// moved to the background (POST /v1/tasks/{id}/background) once the posts are
// accepted, so the tool result is "manually backgrounded" (the shell keeps
// running) and the boundary comes right away. Slash commands and ! shell lines
// still wait for the turn to end, as in Claude Code.
//
// While only a ! command runs, the prompts at the front start a turn beside it.
func (m *model) sendQueuedNow() tea.Cmd {
	if m.shellRunning && !m.running && !m.compacting {
		m.cutShell()
		return nil
	}
	if !m.running || m.compacting {
		return nil
	}
	if m.opts.Client == nil || m.sessionID == "" || m.taskID == "" {
		// The turn's task and session ids arrive with turnStartedMsg and
		// sessionLearnedMsg: steer then, once the inbox can be reached.
		m.steerPending = true
		return nil
	}
	m.steerPending = false
	posts := m.takeSteerable()
	if len(m.posted) == 0 {
		// Only slash commands or ! lines wait: leave the running tool alone.
		return nil
	}
	c, sid, taskID := m.opts.Client, m.sessionID, m.taskID
	bg := m.fgShell != ""
	if bg {
		m.fgShell = ""
		m.toast, m.toastUntil = i18n.T("command moved to the background"), time.Now().Add(3*time.Second)
	}
	cmd := func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var out postResultsMsg
		refused := false // then the others stay behind it: the order is the person's
		for _, p := range posts {
			if !refused {
				ok, err := c.PostTyped(ctx, sid, taskID, p.id, p.text, p.mentions, p.named)
				refused = !ok || err != nil
			}
			out.results = append(out.results, postResultMsg{id: p.id, ok: !refused, refused: refused})
		}
		if bg {
			// After the posts, so the running turn has the messages waiting
			// when its tool returns.
			_, _ = c.BackgroundTask(ctx, taskID)
		}
		return out
	}
	if bg {
		return tea.Batch(cmd, m.pollShells(), m.scheduleShellPoll())
	}
	return cmd
}

// steerIfPending finishes a send-now that arrived before the turn took messages
// (task.started) or its session was known (sessionLearnedMsg).
func (m *model) steerIfPending() tea.Cmd {
	if !m.steerPending {
		return nil
	}
	if !m.running {
		m.steerPending = false
		return nil
	}
	return m.sendQueuedNow()
}

// takeSteerable moves every queued prompt that can reach the running turn
// from queued to posted, in queue order. Slash commands, ! shell lines and
// prompts while compacting stay queued for after the turn.
func (m *model) takeSteerable() []postedMsg {
	var posts []postedMsg
	keep := make([]string, 0, len(m.queued))
	for i, text := range m.queued {
		if m.changesPlace(text) {
			keep = append(keep, m.queued[i:]...) // the rest is for the new conversation or folder
			break
		}
		if m.goesAlone(text) {
			keep = append(keep, text)
			continue
		}
		id := m.nextPostID()
		// before is how many local queued items precede it, so the merged
		// block keeps the operator's order when commands stay behind.
		p := postedMsg{id: id, text: text, before: len(keep), mentions: m.fileMentions(text), named: strings.Split(m.namedFiles(text), "\n")}
		m.posted = append(m.posted, p)
		posts = append(posts, p)
	}
	m.queued = keep
	m.queuePlaceholder()
	return posts
}

// goesAlone reports whether a queued line is more than text for the model: a
// command, a ! line, or a prompt that brings a picture, a file or a workflow.
func (m *model) goesAlone(text string) bool {
	return isShellLine(text) || m.asksWorkflow[text] || m.brings(text) || m.isCommand(text)
}

// takePrompts takes the first prompt out of the queue, and those right behind
// it: as in Claude Code, what was typed meanwhile is one turn, not one for each.
func (m *model) takePrompts() []string {
	n := 1
	if !m.goesAlone(m.queued[0]) {
		for n < len(m.queued) && !m.goesAlone(m.queued[n]) {
			n++
		}
	}
	texts := slices.Clone(m.queued[:n])
	m.queued = m.queued[n:]
	m.queuePlaceholder()
	return texts
}

// sendPrompts starts a turn with prompts that waited.
func (m *model) sendPrompts(texts []string) tea.Cmd {
	for _, text := range texts {
		m.addSent(text)
	}
	if m.goal != nil {
		m.goal.paused = false
	}
	m.startTurn()
	return m.submitTyped(strings.Join(texts, "\n\n"))
}

func (m *model) canDrainQueue() bool {
	return len(m.queued) > 0 && m.mayStartTurn()
}

// mayStartTurn reports whether a turn that nobody asks for now can start.
func (m *model) mayStartTurn() bool {
	return !m.running && !m.moving && !m.compacting && !m.shellRunning && m.question == nil && m.overlay == nil && m.picker == nil && m.memoryPanel == nil && m.skillsPanel == nil && m.pluginPanel == nil && m.info == nil && m.mcpPanel == nil && m.login == nil && m.hooksPanel == nil && m.autocompact == nil && m.bg == nil && m.runs == nil && m.rewindPanel == nil && m.leaving == nil && !m.takingBack() && m.diff == nil && m.resumePanel == nil
}

type advanceQueue struct{}

func (m *model) dispatchQueued() tea.Cmd {
	texts := m.takePrompts()
	text := texts[0]
	if name, args, ok := m.slashLine(text); ok {
		cmd := m.inMain(func() tea.Cmd { return m.execCommandArgs(name, args) })
		if !m.canDrainQueue() {
			return cmd
		}
		return tea.Sequence(cmd, func() tea.Msg { return advanceQueue{} })
	}
	if m.unknownCommand(text) {
		cmd := m.lookUpCommand(text)
		if look := cmd; look != nil {
			cmd = func() tea.Msg {
				msg := look()
				if found, ok := msg.(commandLookedUpMsg); ok {
					found.main = true
					return found
				}
				return msg
			}
		}
		if !m.canDrainQueue() {
			return cmd
		}
		return tea.Sequence(cmd, func() tea.Msg { return advanceQueue{} })
	}
	if strings.HasPrefix(text, "!") && len(text) > 1 {
		return m.startShell(strings.TrimSpace(text[1:]))
	}
	return m.sendPrompts(texts)
}

// postedMsg is a prompt handed to the running turn, awaiting its
// user.message event. before is how many local queued prompts preceded it,
// so the queued block and any unread prompts restored to the queue keep
// the operator's order.
type postedMsg struct {
	id, text        string
	before          int
	mentions, named []string // the files the person typed in it
	arrived         bool     // the daemon said that it has it
}

// postResultMsg reports whether the running turn took a posted prompt.
type postResultMsg struct {
	id      string
	ok      bool
	unknown bool // no answer: it may have arrived
	refused bool // of several: sent again when the turn has begun
}

// postResultsMsg carries the outcomes of a send-now's posts, in queue order.
type postResultsMsg struct {
	results []postResultMsg
}

// postToTurn hands the prompt just queued to the running turn, which reads
// it at its next tool boundary, as Claude Code. Commands, shell lines and
// prompts while compacting stay in the local queue and go after the turn, and
// so do prompts with pictures: a message to a running turn is text.
func (m *model) postToTurn(text string) tea.Cmd {
	c, sid, taskID := m.opts.Client, m.sessionID, m.taskID
	if c == nil || sid == "" || taskID == "" || !m.running || m.compacting || strings.HasPrefix(text, "!") || m.asksWorkflow[text] || m.brings(text) {
		return nil
	}
	if _, _, ok := m.slashLine(text); ok || slices.ContainsFunc(m.queued, m.changesPlace) {
		return nil
	}
	n := len(m.queued)
	if n == 0 || m.queued[n-1] != text {
		return nil
	}
	m.queued = m.queued[:n-1]
	id := m.nextPostID()
	m.posted = append(m.posted, postedMsg{id: id, text: text, before: len(m.queued)})
	mentions, named := m.fileMentions(text), strings.Split(m.namedFiles(text), "\n")
	m.queuePlaceholder()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ok, err := c.PostTyped(ctx, sid, taskID, id, text, mentions, named)
		return postResultMsg{id: id, ok: ok && err == nil, unknown: client.Unanswered(err)}
	}
}

// applyPostResult puts a prompt the turn refused back in the queue.
func (m *model) applyPostResult(msg postResultMsg) {
	if msg.unknown {
		return // the turn may read it still: when it has ended without, it is sent again
	}
	for i, p := range m.posted {
		if p.id == msg.id && msg.ok {
			m.posted[i].arrived = true
			return
		}
		if p.id == msg.id {
			m.posted = append(m.posted[:i:i], m.posted[i+1:]...)
			at := min(max(p.before, 0), len(m.queued))
			m.queued = append(m.queued[:at:at], append([]string{p.text}, m.queued[at:]...)...)
			m.queuePlaceholder()
			return
		}
	}
}

// applyUserMessage moves prompts the turn read into the conversation.
func (m *model) applyUserMessage(ev *core.Event) {
	ids := anyStrings(ev.Data["ids"])
	texts := anyStrings(ev.Data["texts"])
	m.flushAnswer()
	for i, id := range ids {
		if m.shellAid.read(id) {
			continue
		}
		text := ""
		if i < len(texts) {
			text = texts[i]
		}
		for j, p := range m.posted {
			if p.id == id {
				text = p.text
				m.posted = append(m.posted[:j:j], m.posted[j+1:]...)
				break
			}
		}
		if text != "" {
			m.addSent(text)
		}
	}
	// A UserPromptSubmit hook refused them: the model never saw them.
	if blocked, _ := ev.Data["blocked"].(bool); blocked {
		reason, _ := ev.Data["reason"].(string)
		m.history = append(m.history, m.errorLine(i18n.F("a hook blocked this message: %s", termtext.Printable(reason))))
	}
	m.addPromptFiles(ev)
	m.queuePlaceholder()
}

// reclaimPosted returns prompts an ended turn never read to the queue in
// their original order, so they go as the next turns (the daemon dropped
// them).
func (m *model) reclaimPosted() {
	if m.running || len(m.posted) == 0 || m.takingBack() {
		return
	}
	if len(m.queued) == 0 {
		for _, p := range m.posted {
			m.queued = append(m.queued, p.text)
		}
	} else {
		m.queued = m.queuedTexts()
	}
	m.posted = nil
	m.queuePlaceholder()
}

// leavePostedOnExit tells the daemon that this terminal will not send again what
// the running turn has not read.
func leavePostedOnExit(ctx context.Context, m *model, hungUp bool) {
	if !m.running || len(m.posted) == 0 || m.opts.Client == nil {
		return
	}
	ids := make([]string, len(m.posted))
	for i, p := range m.posted {
		ids[i] = p.id
	}
	wait := 5 * time.Second
	if hungUp {
		wait = hangupWait
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), wait)
	defer cancel()
	_ = m.opts.Client.LeaveMessages(ctx, m.sessionID, ids) // an older daemon does not know it
}

// mergeQueued lists posted prompts and local queued prompts in the order the
// operator entered them: posted prompts carry the count of local items that
// preceded them.
func (m *model) mergeQueued() []string {
	items := m.waitingItems()
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.text
	}
	return out
}

// queuedTexts is what the queue block shows, in entry order.
func (m *model) queuedTexts() []string { return m.mergeQueued() }
