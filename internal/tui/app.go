package tui

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/term"
	"github.com/muesli/termenv"

	"github.com/jymchng/onlybash/internal/agentdefs"
	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/i18n"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/memory"
	_ "github.com/jymchng/onlybash/internal/quietterm/restore" // no command asks the terminal anything as it starts
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/termtext"
)

// modeOrder is the shift+tab cycle order.
var modeOrder = []core.AutonomyMode{core.ModeGuided, core.ModeAdaptive, core.ModeAutonomous}

type (
	// turnStartedMsg carries the task id returned by submission.
	turnStartedMsg struct {
		taskID, program string   // see client.TaskRef.TakenForProgram
		sent            int      // on another computer: 1 + the turn that sent it
		told            []string // of the files, see sending
	}
	// streamOpenedMsg carries an open SSE stream.
	streamOpenedMsg struct {
		stream *client.EventStream
		cancel context.CancelFunc
		taskID string
	}
	// eventMsg is one decoded SSE event.
	eventMsg struct{ ev *core.Event }
	// resultMsg is the terminal task result fetched after completion.
	resultMsg struct {
		res   *client.TaskResult
		err   error
		final *core.Event
	}
	// streamEndMsg reports the end of the stream.
	streamEndMsg struct {
		err    error
		taskID string
	}
	// streamReconnectFailedMsg reports that reopening the event stream
	// after a drop failed.
	streamReconnectFailedMsg struct {
		err    error
		taskID string
	}
	// turnErrMsg reports a failure before or during submission.
	turnErrMsg struct{ err error }
)

// notifyOpenedMsg carries the opened notification stream.
type notifyOpenedMsg struct {
	stream *client.NotificationStream
	err    error
	off    bool // server does not support /v1/events/stream
	// session is the one the stream was opened for (two_places.go).
	session string
}

// notifyEventMsg is one change notification.
type notifyEventMsg struct{ note client.Notification }

// notifyEndMsg reports the notification stream ending.
type notifyEndMsg struct {
	err    error
	stream *client.NotificationStream
}

// model is the Bubble Tea model for the chat client. It has over 8 KB, so its
// methods take a pointer: a copy at each call made the program 400 KB larger
// (PRD-036). Those with a value receiver change their copy and return it. A
// command runs outside the update loop: give it values, not the pointer.
type model struct {
	// sockets caches each session's control-socket address for /status.
	sockets map[string]string
	opts    Options
	styles  *styles
	width   int
	height  int

	input   promptInput
	history []string // committed transcript blocks
	scroll  int      // lines scrolled up from the bottom
	// metrics remembers the last drawn transcript height, so scrolling
	// stops at the top (View has a value receiver, hence the pointer).
	metrics *viewMetrics
	// rc caches each history entry's spaced line layout (PRD-001).
	rc *renderCache
	// answerBuf is what addAnswer grows m.answer in.
	answerBuf *answerText
	// lead is a line drawn above the history: the agent view's origin.
	lead string
	// find is the transcript search (ctrl+f), kept behind a pointer like
	// the other rarely-used structures.
	find *searchState
	sel  *selection // marked with the mouse
	// waiting is the command whose answer is awaited (waiting.go).
	waiting *waitState
	// answeredApprovals are prompts already answered here (see
	// openAgentQuestion).
	answeredApprovals map[string]bool

	taskID     string
	started    time.Time
	tools      int
	toolNames  []string
	toolActs   []toolAct      // this turn's tool calls, for the summary line
	actIndex   map[string]int // tool_call_id → toolActs index
	agentRows  map[string]*agentRow
	lastTaskID string
	answer     string
	tokens     int64
	cost       float64
	turn       int
	interrupts int
	// startSource is said with the next prompt, for the SessionStart hooks;
	// used: this terminal sent a prompt in the conversation, so leaving it
	// ends it; ending is closed when the SessionEnd hooks of the one before
	// are through; hooksOf is the event whose hooks the turn waits for.
	startSource string
	startedAs   string // the last one sent, to say again when Esc stops its hooks
	ending      chan struct{}
	hooksOf     string
	exitArmed   time.Time // first ctrl+c on an idle prompt; see exitWindow
	// viewPermSaved is the main conversation's permission mode while a
	// hub session (with its own mode) is on screen; see view_permission.go.
	viewPermSaved *core.PermissionMode
	// permOut are the mode changes the server has not confirmed (the first is
	// on its way); permGen counts the changes seen here, so that an answer
	// from before one is not shown after it (view_permission.go).
	permOut []permissionPush
	permWas core.PermissionMode // before the first of permOut
	permGen int
	stream  *client.EventStream
	cancel  context.CancelFunc
	// streamSeq is the last stored event sequence rendered in this turn;
	// a reconnect resumes after it.
	streamSeq int64
	// reconnects counts consecutive failed reconnects (a successful open
	// resets it); reconnectRow is the transcript row of the
	// "Reconnecting…" notice, -1 when there is none.
	reconnects   int
	reconnectRow int
	// notes is the long-lived /v1/events/stream subscription (PRD-002); nil
	// until opened, and pushOff when the server does not support it.
	notes     *client.NotificationStream
	noteStart time.Time
	err       error

	// Slash command menu state.
	*slashMark
	mentionSel     int
	knownAgents    []agentSummary
	agentDefs      []agentdefs.Definition // agents defined in files
	subagents      []subagentEntry
	overlay        *overlayState // agent hub
	hubPreferences hubPreferences

	// Agent UX state (see subagentview.go).
	rootTasks   []string          // main-conversation task ids, oldest first
	agentNames  map[string]string // agent id → name cache
	panelSel    int               // selected panel row (0 = main)
	panelSelKey string            // task id of the selected row ("" = main)
	viewKey     string            // task id (or session:<id>) on screen; "" = main
	viewEntry   *subagentEntry    // snapshot of the viewed agent
	view        *agentView        // its transcript
	picker      *modelPicker      // the /model sheet, when open
	autocompact *autocompactSheet // the /autocompact slider, when open
	question    *questionSheet    // the agent's ask_user_question dialog
	memoryPanel *memorySheet
	indexer     *memory.Indexer // for /memory; made on first use
	skillsPanel *skillsSheet    // the /skills panel, when open
	pluginPanel *pluginSheet    // the /plugin panel, when open
	// Background shells (bgshells.go).
	shells         []client.Shell  // the session's shells, last poll
	shellSeen      map[string]bool // ended shells already announced
	sessionNotices map[string]bool // notices of other sessions already drawn
	runs           *runSheet       // /workflows, when open
	bg             *bgSheet        // the Background dialog, when open
	fgShell        string          // tool call id of the foreground bash the turn waits on
	toast          string          // a passing notice above the prompt
	toastUntil     time.Time
	goal           *goalState // /goal, while set
	flow           *flowState // /goal-max: the session's run, while followed
	// Shared goals (goal_shared.go): clientID names this terminal as a
	// driver; goalSynced/viewGoalSynced are what was last stored, and on
	// which session; mainRemote/viewRemote are goals other terminals
	// stored; viewDrive is a goal this terminal drives on a viewed session,
	// whose notes go under that session's transcript.
	clientID string
	// The other terminals that show this conversation (two_places.go), and
	// the session the notification stream was opened for.
	others, othersGen                 int
	notesFor                          string
	goalSynced, goalSyncedSID         string
	viewGoalSynced, viewGoalSyncedSID string
	mainRemote, viewRemote            *core.SessionGoal
	viewDrive                         *goalState
	viewNotes                         []string
	spending                          *spendingView // in /usage
	info                              *infoSheet    // /status, /usage, /goal sheet
	mcpPanel                          *mcpSheet     // the /mcp panel
	login                             *loginSheet   // the /login panel
	hooksPanel                        *hooksSheet   // the /hooks panel
	permPanel                         *permSheet    // the /permissions dialog
	permBlocks                        []permBlock   // "Recently blocked" in /permissions
	// /rewind (PRD-059): the open preview, the prompt it last went back to,
	// and the session files were last restored in.
	rewindPanel *rewindSheet
	leaving     *leaveSheet   // leave.go
	queueState  *queueState   // queue_takeback.go
	diff        *diffPanel    // /diff
	side        *diffSide     // and beside the conversation
	resumePanel *ResumePicker // PRD-077
	rewound     rewindTarget
	restoredIn  string

	// Session totals for /usage and /status.
	launched   time.Time
	sessCost   float64
	sessTokens int64
	sessAPI    time.Duration
	sessTurns  int
	sessTools  map[string]int
	// openTool is the call whose tool row waits for its ⎿ result; notices
	// arriving meanwhile are held so they do not split the row from it.
	openTool    string
	heldNotices []string
	lastPlan    string          // the agent's latest plan (exit_plan_mode), for /plan
	askCalls    map[string]bool // call ids of ask_user_question, exit_plan_mode and todo_write (no tool row: the dialog and its answer, or the list, show instead)
	provider    string          // the agent's provider, as /model shows it
	queued      []string
	// Consecutive tool calls fold into groups (tool_groups.go); ctrl+o
	// expands them when a group is newer than any agent row.
	toolGroups     map[string]*toolGroup
	toolGroupSeq   int
	toolActsByCall map[string]*toolGroupAct
	toolRun        toolRun
	// inputHistory is what was typed before in this project (↑/↓);
	// histPos is the entry shown (-1: none), typed.draft the input it
	// replaced. See input_history.go.
	inputHistory []string
	histPos      int
	// posted are prompts handed to the running turn (POST …/messages)
	// that it has not read yet; they show with the queue.
	posted        []postedMsg
	chordAt       time.Time
	escAt         time.Time    // esc with nothing to stop: a second one clears or rewinds
	undo          []draftState // ctrl+_
	kills         []string     // deleted text, for ctrl+y and alt+y
	yankAt        int
	stopped       *stoppedBlock // offered above the input after such a turn
	stopRequested map[string]bool
	files         []string
	repos         []string       // git repositories @ can mention (workspace, children, add-dirs)
	errTexts      map[int]string // error marker id → the message it stands for
	errNext       int            // last error marker id handed out
	expandedErrs  map[int]bool   // errors ctrl+o expanded in place
	errTimes      map[int]time.Time
	transcript    *transcriptView // ctrl+o
	todos         []todoItem      // the agent's todo list (todo.updated), drawn above the composer
	commandStart  time.Time
	agents        int       // live session count for the footer badge
	remoteAgents  int       // of those, sessions on other hosts
	remoteHost    string    // their host, when they share one
	styleShown    [2]string // the row "Output style" of the open sheet
	stashedDraft  []string
	stashCursor   int
	pasteHead     []string       // prompt rows above the row being edited
	pasteTail     []string       // prompt rows below the row being edited
	pastes        map[int]string // "[Pasted text #N]" tokens: N → the pasted text
	pasteSeq      int            // last N given to a paste token this session
	sessionID     string         // conversation session, reused across turns
	pendingTitle  string         // /rename before the session existed
	// /clear (clear_cmd.go): conv counts the conversations of this terminal,
	// so late answers for one it left are dropped; convSince is when this one
	// was opened; previous is the one /clear left; modelFrom is the one whose
	// /model choice the next one takes over; parked is what is shown of the
	// agents of conversations left.
	conv           int
	convSince      time.Time
	previous       string
	modelFrom      string
	parked         map[string]parkedAgents
	answers        []string       // each turn's final answer, for /copy
	ctxUsed        int            // context tokens of the last model call, for /context
	answered       *lastAnswer    // what /model and /effort would cost (switch_cost.go)
	switchAsk      *switchAsk     // the question about it
	ctxLimit       int            // the autocompact threshold it is measured against
	ctxParts       map[string]int // estimated tokens by category, for /context
	saidCut        string         // the last warning about cut instructions
	imports        []importRow    // what the last run's instruction files imported, for /context
	statusText     string         // the statusLine command's last output
	statusAsked    bool           // the agent is to write a status line
	status         *statusState
	statusRequests int               // answers of the model, for the status line
	keysIn         *escapeReader     // the terminal's keys and answers, nil without one
	notify         *notifier         // terminal notifications (PRD-072)
	aside          *asides           // suggested prompt, recap (aside.go) and rate limits
	outChars       int               // model output this turn, for the working line's ↓ tokens
	keymap         map[string]string // keybindings.json (keyFile.keys)
	themes         *themePicker
	chordKey       string // the first key of a chord bound there
	chordKeyAt     time.Time
	backgrounded   *BackgroundedError // set by /background; Run returns it
	moved          *MovedError        // set by /cd; Run returns it
	pluginsSeen    *seenPlugins       // for /reload-plugins; nil: not read
	skillList      []skills.Skill     // this project's skills (extensions.go)
	skillsAt       string             // the skill that /skills opens on (skill_doctor.go)
	toldOnce       map[string]bool    // builtins that the project replaces (runSkill), warnings of agents (agentWarnings)
	skillCmds      []slashCommand     // their slash-menu rows
	mcpStatus      []mcp.Status       // MCP servers, as last fetched
	shellCancel    context.CancelFunc // stops it
	ctxPercent     int                // context used, as a share of the auto-compact threshold
	// promptIn, promptCacheRead and promptCacheWrite sum the prompt tokens
	// of this session's requests by how the provider billed them (PRD-044).
	promptIn, promptCacheRead, promptCacheWrite int64
	// retry is the model request waiting to be sent again (PRD-045); nil
	// when none is.
	retry *retryWait
	// liveTails are the newest output lines of running commands by tool
	// call id (tool.output, PRD-048); dropped when the call ends.
	liveTails map[string]string
	// earlierAt is the history index of the "earlier messages" row of a
	// tail-first resume, 0 when there is none (PRD-049).
	earlierAt int
	// earlier holds what a tail-first resume drew and how many entries
	// came before it (nil when all are drawn).
	earlier *earlierState
	// confirmSchedule is the schedule the next line saves or drops (PRD-063).
	confirmSchedule *core.ScheduleRequest
	reminders       *reminderState // as last read, never changed
	// histSearch is the open ctrl+r search (PRD-051).
	histSearch *historySearch
	// vim is vim mode, nil while it is off (vim_prompt.go).
	vim *vimPrompt
	// mentionCache holds the last @ filter's file rows (PRD-050).
	mentionCache *mentionFileCache
	// suggest is the state of the fileSuggestion command.
	suggest fileSuggestions
	// shellAid completes "!" lines and keeps their output (shell_complete.go).
	shellAid *shellAid

	// Animation state: the glyph advances on a timer while the display verb
	// persists for a few seconds, matching the captured reference.
	animFrame int
	verb      string
	tip       string
	tipStart  time.Time

	*provenance // what in the prompt was not typed

	// Pointers and a map before the run of bools: no padding (TestModelCopySize).
	tab          *tabTitle       // tab_title.go
	asksWorkflow map[string]bool // sent prompts that ask for a workflow, until their task starts

	// Side by side, so that eight take the room of one (TestModelCopySize).
	plain             bool
	running           bool
	used              bool
	notesOff          bool
	notePending       bool
	notePerm          bool // the mode of the session on screen may have changed
	noteDirtyTasks    bool
	noteDirtySessions bool
	noteDebounceArmed bool
	showHelp          bool
	mentionOpen       bool
	menuOpen          bool
	detachArmed       bool // the armed ctrl+c detaches an attached session's running turn
	exitByD           bool // ctrl+d armed the exit, not ctrl+c
	panelFocus        bool // the agent panel owns ↑/↓/enter/x/esc
	shellPollArmed    bool
	bgFocus           bool // ↓ focused the footer's shell count
	autoTurn          bool // the running turn was started by a shell's end
	serverWakes       bool // the server starts those turns itself (PRD-065)
	agentWake         bool // a background agent finished: tell the main agent
	polling           bool // an agentPollMsg tick is scheduled
	loadLate          bool // see loadAgain
	loading           bool // a tree fetch is in flight
	hubLoading        bool // a hub fetch is in flight (one at a time)
	expandTools       bool
	steerPending      bool // ctrl+x ctrl+s pressed before the turn's ids were known
	compacting        bool
	chordX            bool // ctrl+x pressed, awaiting the second key
	todosHidden       bool // ctrl+t
	todosPinned       bool
	undone            bool
	undoTyping        bool
	yanked            bool   // the last key was one of them
	turnBlocked       bool   // auto mode blocked something this turn
	agentBlocked      bool   // and in a subagent that ended: not offered yet
	confirmRestart    bool   // the next line answers "Restart the daemon? (y/n)"
	offered           string // the ID of that block, and of the last one that
	offeredTwice      string // is not offered again, nor what is older
	counting          bool   // a countdownMsg is on its way
	teamList          bool   // todos is the list shared with the agents (team_tasks.go)
	idleOpen          bool   // the panel shows every idle teammate
	stashedShell      bool
	titleAuto         bool // the title is not one the person gave
	ctxOnDemand       bool // MCP tools were sent by name
	joins             bool // a copy that lays out rows with joinBit
	whole             bool // a copy that shows all it has, whatever /focus says
	stray             bool // text was typed that a question or panel does not take: the next Enter is no answer
	progressBar       bool // the terminal shows progress; progressOn is what it shows
	progressOn        bool
	moving            bool // /cd asks, or is about to leave: nothing is sent
	keywordOff        bool // the word ultracode in the prompt asks for nothing
	shellMode         bool // "!" typed on an empty prompt; see shell.go
	shellRunning      bool // a shell-mode command is running
	animScheduled     bool
}

// newModel builds the initial model.
func newModel(o Options) model {
	m := new(model)
	m.setUp(&o)
	return *m
}

// setUp fills an empty model. o is newModel's own copy.
func (m *model) setUp(o *Options) {
	m.slashMark = new(slashMark)
	ti := &m.input
	ti.Model = textinput.New()
	ti.Placeholder = defaultPlaceholder
	ti.Prompt = "❯ "
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.Focus()
	ti.CharLimit = 8192

	plain := o.Plain || plainForced(o.Out)
	if o.Workspace == "" && o.headerDir == "" {
		o.headerDir, _ = os.Getwd()
	}
	m.provenance = &provenance{}
	m.mentionCache = &mentionFileCache{n: -1}
	m.shellAid = &shellAid{}
	m.notify = &notifier{}
	m.status = &statusState{}
	m.metrics = &viewMetrics{}
	m.rc = &renderCache{}
	m.launched = time.Now()
	m.convSince = time.Now()
	m.titleAuto = o.TitleAuto
	m.opts = *o
	m.sessionID = o.SessionID
	m.startSource = o.SessionStart
	m.styles = newStyles(plain)
	m.plain = plain
	m.turn = -1
	m.aside = &asides{recapped: -1}
	m.side = &diffSide{}
	codeOff.Store(syntaxOff(o))
	m.setProseWidth()
	m.startView()
	m.reconnectRow = -1
	m.agentNames = map[string]string{}
	m.stopRequested = map[string]bool{}
	m.errTexts = map[int]string{}
	m.expandedErrs = map[int]bool{}
	m.provider = o.Provider

	if isTTY(o.Out) {
		n := newNotifier(o.NotifChannel, os.Getenv)
		m.notify = &n
	}
	// A resumed conversation is drawn below, before the first window size
	// message: at the default width its lines would break elsewhere than
	// those of earlier messages loaded later.
	if f, ok := termtext.File(o.Out); ok && f != nil {
		if w, _, err := term.GetSize(f.Fd()); err == nil && w > 0 {
			m.width = w
		}
	}
	// Animation state: seed the verb and tip so the working view is complete
	// from the first frame.
	now := time.Now()
	m.verb = m.opts.randomVerb()
	m.tipStart = now
	m.startExtras()

	if f, err := readKeybindings(); err == nil && !o.SafeMode {
		m.keymap = f.keys
	}
	m.aside.keys.watched = !o.SafeMode
	m.aside.keys.changed()
	m.histPos = -1
	m.typed = new(typedHistory)
	m.loadPrompts()
	m.history = append(m.history, headerMarker)
	if o.FromClaudeCode && !o.SafeMode && !o.RemoteServer {
		m.history = append(m.history, "  "+i18n.Look(newcomerLine)+"\n\n")
	}
	if o.LanguageNote {
		m.history = append(m.history, "  "+LanguageNote(os.Getenv)+"\n\n")
	}
	if n := len(o.Announcements); n > 0 {
		m.history = append(m.history, announcement(m.styles, o.Announcements[rand.IntN(n)]))
	}
	if o.JustUpdated {
		if n := updateNotice(m.styles, o.UpdatedFrom, o.Version); n != "" {
			m.history = append(m.history, n)
		}
	}
	if o.HistoryEarlier > 0 {
		m.earlierAt = len(m.history)
		m.history = append(m.history, earlierRow(m.styles, o.HistoryEarlier))
	}
	if len(o.History) > 0 {
		m.history = append(m.history, renderTranscriptEntries(o, m.styles, o.History, flowWidth))
		m.focusResumed(o.History)
	}
	m.startEarlier(o.History, o.HistoryEarlier)
	if o.Warning != "" {
		m.history = append(m.history, warningMarker)
	}
	if o.ResumeTask != "" {
		m.startTurn()
		m.taskID = o.ResumeTask
		m.rootTasks = append(m.rootTasks, o.ResumeTask)
	}
	m.cleanInitialPrompt()
	o.InitialPrompt = m.opts.InitialPrompt
	if o.InitialPrompt != "" {
		m.recordInput(o.InitialPrompt)
		m.notePaste("argument: " + o.InitialPrompt) // a script may have written it
		if m.running {
			m.enqueue(o.InitialPrompt)
		} else if !m.isCommand(o.InitialPrompt) { // a command: Init
			m.history = append(m.history, RenderUserTurn(o, wrapPrompt(o.InitialPrompt, flowWidth)))
			m.startTurn()
		}
	}
	m.noted = &noticeLog{}
	if o.AgentHub {
		m.overlay = &overlayState{hubPreferences: m.hubPreferences}
	}
	m.spelling = newSpelling(&m.opts)
	if o.CameFrom != nil {
		m.arrive(o.CameFrom)
	}
	m.animScheduled = m.animationVisible()
	m.clientID = newClientID()
	m.setEditorMode(o.EditorMode)
	if o.Client != nil {
		m.opts.Client = o.Client.AsTerminal(m.clientID)
	}
}

// Init starts the background data loads and event timers.
func (m model) Init() tea.Cmd { return m.begin() }

func (m *model) begin() tea.Cmd {
	m.keysIn.begin()
	var resume tea.Cmd
	if m.opts.ResumeTask != "" {
		resume = m.openStream(m.opts.ResumeTask)
	} else if m.isCommand(m.opts.InitialPrompt) {
		resume = func() tea.Msg { return launchCommand{} }
	} else if m.opts.InitialPrompt != "" {
		resume = m.submitWith(m.opts.InitialPrompt, "", strings.Join(m.fileMentions(m.opts.InitialPrompt), "\n"), nil, nil)
	}
	if resume == nil && m.opts.GoalFlow == nil {
		resume = m.lookAtResumed()
	}
	if m.opts.GoalFlow != nil && resume == nil {
		resume = func() tea.Msg { return startFlowAtLaunch{} }
	}
	var frame tea.Cmd
	if m.animScheduled {
		frame = m.animTick()
	}
	return tea.Batch(m.tellOpened(), m.showTitle(), resume, frame, m.checkServerWakes(), m.maybeLoadEarlier(), m.loadHub(true), m.loadMentionSources(),
		m.loadSkills(false), m.loadMCP(false, true), m.loadHooks(true), scheduleInbox(), m.askBackground(), m.watchTheme(), m.nextBackground(), m.askStatus(), m.statusAtStart(), m.statusTimer(), m.askPR(), m.askSurroundings(),
		m.fetchGoal(m.sessionID), m.loadTeamTasks(), m.noticeEnds(), m.openNotes(), // a resumed or attached session's goal
		m.pollShells(),        // what it left running
		m.findFlow(nil, true)) // and its goal-max
}

// openNotes subscribes to GET /v1/events/stream once. When the server is too
// old (404) the TUI keeps its existing polling loops unchanged.
func (m *model) openNotes() tea.Cmd {
	c := m.opts.Client
	if c == nil || m.notes != nil || m.notesOff {
		return nil
	}
	return m.dialNotes()
}

// dialNotes opens the stream, which also tells the server the session on
// screen (two_places.go).
func (m *model) dialNotes() tea.Cmd {
	c, session := m.opts.Client, m.shownSession()
	filter := map[string]string{}
	if session != "" {
		filter = map[string]string{"terminal": m.clientID, "viewing": session}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		stream, err := c.StreamNotifications(ctx, filter)
		if err != nil {
			cancel()
			return notifyOpenedMsg{err: err}
		}
		if stream.Status == http.StatusNotFound {
			cancel()
			return notifyOpenedMsg{off: true}
		}
		// Cancelling the stream's context closes the connection.
		stream.Cancel = cancel
		return notifyOpenedMsg{stream: stream, session: session}
	}
}

// readNote waits for the next notification.
func (m *model) readNote() tea.Cmd {
	s := m.notes
	if s == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case n, ok := <-s.Notifications:
			if !ok {
				return notifyEndMsg{stream: s}
			}
			return notifyEventMsg{note: n}
		case err := <-s.Errs:
			return notifyEndMsg{err: err, stream: s}
		}
	}
}

// Update implements tea.Model.
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.metrics != nil {
		m.metrics.updates++
	}
	if cmd, done := m.presence(msg); done {
		return m, cmd
	}
	was := m
	cmd := m.updated(&was, msg)
	return m, cmd
}

// feed gives the model keys one after the other, as if each came by itself.
func (m *model) feed(keys []tea.KeyMsg) tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(keys))
	var cur tea.Model = *m
	for _, k := range keys {
		next, cmd := cur.Update(k)
		cur, cmds = next, append(cmds, cmd)
	}
	*m = cur.(model)
	return tea.Batch(cmds...)
}

// updated is Update on its own copy of the model; was is the one before.
func (m *model) updated(was *model, msg tea.Msg) tea.Cmd {
	if k, ok := msg.(tea.KeyMsg); ok && k.Type == tea.KeyRunes && !k.Paste && !k.Alt && len(k.Runes) > 1 {
		runes := k.Runes
		if m.questionReady() {
			if m.question.takesText(k) {
				cmd, _ := m.questionKey(k)
				m.finishUpdate(was, &cmd, -1)
				return cmd
			}
			// It is no row of the question, whatever it holds, and an Enter in
			// it sends nothing: a paste for the prompt line.
			k.Paste = true
			return m.updated(was, k)
		}
		// Unbracketed multiline paste arrives as one rune burst on some
		// terminals. Treat each newline as Enter, matching Claude Code.
		if containsNewline(string(runes)) {
			var keys []tea.KeyMsg
			for _, line := range splitLines(string(runes)) {
				for _, r := range line {
					keys = append(keys, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				}
				keys = append(keys, tea.KeyMsg{Type: tea.KeyEnter})
			}
			stash := m.stashedDraft // not back between two of the lines
			m.stashedDraft = nil
			cmd := m.feed(keys)
			m.stashedDraft = stash
			return cmd
		}
		// Keys read in one burst (fast typing, a paste without bracketed
		// paste) arrive as one message whose String() is the text: typed
		// "end", "up" or "enter" then matched those keys' bindings and the
		// word was lost. When every rune would only be typed, the burst is
		// inserted as text in this one Update (PRD-006); otherwise the runes
		// are fed one at a time, each through the key bindings.
		if m.burstIsText(k.Runes) {
			if m.sel != nil {
				m.sel.on = false
			}
			draft := m.draftState()
			cmd := m.typeText(k.Runes)
			m.noteDraft(draft, k)
			m.finishUpdate(was, &cmd, -1)
			return cmd
		}
		keys := make([]tea.KeyMsg, len(runes))
		for i, r := range runes {
			keys[i] = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		}
		return m.feed(keys)
	}
	// Scrolled up, the lines on screen stay put while output arrives
	// below them (the offset counts from the bottom).
	before := -1
	_, isMouse := msg.(tea.MouseMsg)
	// Earlier messages arrive above them, where the offset does not count.
	_, isEarlier := msg.(earlierLoadedMsg)
	// A resize puts what was in view back itself.
	_, isResize := msg.(tea.WindowSizeMsg)
	_, isReflow := msg.(reflowMsg)
	if _, isBig := msg.(bigLaidMsg); isBig {
		isReflow = true
	}
	if _, isDiff := msg.(diffReadMsg); isDiff {
		isResize = true // the panel may open beside it
	}
	if _, isKey := msg.(tea.KeyMsg); (m.scroll > 0 || m.staysPut()) && !isKey && !isMouse && !isEarlier && !isResize && !isReflow {
		before = m.bodyLines()
	}
	var draft draftState
	k, isKey := msg.(tea.KeyMsg)
	if isKey {
		draft = m.draftState()
	}
	_, cmd := m.update(msg)
	if m.vim != nil {
		m.vimSettle(msg)
	}
	if isKey {
		m.noteDraft(draft, k)
		if k.Type == tea.KeyEnter {
			m.draftBack(was)
		}
	}
	m.finishUpdate(was, &cmd, before)
	return cmd
}

// finishUpdate is Update's common tail: it keeps a scrolled-up view in
// place as the transcript changes (before is the line count measured
// before the update, or -1), and drains the queue, arms the animation and
// syncs goals. was is the model before the update; what else is to be done
// joins cmd.
func (m *model) finishUpdate(was *model, next *tea.Cmd, before int) {
	cmd := *next
	if before >= 0 && m.scroll == 0 && m.viewKey == was.viewKey && m.conv == was.conv && m.staysPut() {
		m.stayPut(before)
	} else if before >= 0 && m.scroll > 0 && m.viewKey == was.viewKey {
		// The transcript also shrinks (an agent's tool lines fold into
		// "Done"), so follow it both ways.
		if grew := m.bodyLines() - before; grew != 0 {
			m.scroll = max(1, min(m.scroll+grew, m.maxScroll()))
		}
	}
	if fit := m.syncPlan(); fit != nil {
		cmd = tea.Batch(cmd, fit)
	}
	if hold := m.settleQuestion(); hold != nil {
		cmd = tea.Batch(cmd, hold)
	}
	if ask := m.suggestFiles(); ask != nil {
		cmd = tea.Batch(cmd, ask)
	}
	if ask := m.checkSpelling(); ask != nil {
		cmd = tea.Batch(cmd, ask)
	}
	if list := m.syncShellPaths(); list != nil {
		cmd = tea.Batch(cmd, list)
	}
	m.keepNotice(was)
	if m.toast != was.toast || m.toastUntil != was.toastUntil {
		if ends := m.noticeEnds(); ends != nil {
			cmd = tea.Batch(cmd, ends)
		}
	}
	m.noteAway()
	m.typedDue()
	m.keepSelection()
	if ask := m.goOnTakingBack(); ask != nil {
		cmd = tea.Batch(cmd, ask)
	}
	m.reclaimPosted()
	if !m.running {
		m.modelStarted() // over, or never sent
	}
	if move := m.movePlan(); move != nil {
		cmd = tea.Batch(cmd, move)
	}
	if pass := m.passShellOutput(); pass != nil {
		cmd = tea.Batch(cmd, pass)
	}
	if m.canDrainQueue() {
		queuedCmd := m.dispatchQueued()
		cmd = tea.Batch(cmd, queuedCmd)
	}
	if !m.counting && (m.question.ticks() || m.rowsTick()) {
		m.counting = true
		cmd = tea.Batch(cmd, tea.Tick(time.Second, func(time.Time) tea.Msg { return countdownMsg{} }))
	}
	if !m.animScheduled && m.animationVisible() {
		m.animScheduled = true
		cmd = tea.Batch(cmd, m.animTick())
	}
	if sync := m.syncGoals(); sync != nil {
		cmd = tea.Batch(cmd, sync)
	}
	if follow := m.followShown(); follow != nil {
		cmd = tea.Batch(cmd, follow)
	}
	if m.find != nil {
		if search := m.syncSearch(); search != nil {
			cmd = tea.Batch(cmd, search)
		}
	}
	if follow := m.followTranscript(was.running); follow != nil {
		cmd = tea.Batch(cmd, follow)
	}
	if ask := m.askFocusDiff(); ask != nil {
		cmd = tea.Batch(cmd, ask)
	}
	if show := m.showProgress(); show != nil {
		cmd = tea.Batch(cmd, show)
	}
	if title := m.showTitle(); title != nil {
		cmd = tea.Batch(cmd, title)
	}
	if state := m.showStatus(); state != nil {
		cmd = tea.Batch(cmd, state)
	}
	if due := m.idleDue(was, time.Now()); due != nil {
		cmd = tea.Batch(cmd, due)
	}
	if due := m.prDue(was); due != nil {
		cmd = tea.Batch(cmd, due)
	}
	if due := m.statusChanged(was); due != nil {
		cmd = tea.Batch(cmd, due)
	}
	if due := m.noticeDue(was); due != nil {
		cmd = tea.Batch(cmd, due)
	}
	if due := m.asideDue(was); due != nil {
		cmd = tea.Batch(cmd, due)
	}
	if due := m.hookNotice(was); due != nil {
		cmd = tea.Batch(cmd, due)
	}
	if due := m.paidDue(); due != nil {
		cmd = tea.Batch(cmd, due)
	}
	if due := m.sideDue(was); due != nil {
		cmd = tea.Batch(cmd, due)
	}
	*next = cmd
}

// update changes m, and returns it as Update does.
func (m *model) update(msg tea.Msg) (*model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.MouseMsg:
		_, cmd := m.handleMouse(msg)
		if msg.Button == tea.MouseButtonWheelUp {
			// Near the top, the wheel loads earlier messages (PRD-049).
			return m, tea.Batch(cmd, m.maybeLoadEarlier())
		}
		return m, cmd

	case tea.WindowSizeMsg:
		reflow := m.fitWindow(msg.Width, msg.Height)
		// A short tail that leaves the screen half empty loads more.
		return m, tea.Batch(reflow, m.maybeLoadEarlier())

	case reflowMsg:
		return m, m.reflowNext()

	case bigLaidMsg:
		return m, m.bigLaid(msg)

	case waitShowMsg:
		msg.w.shown = true
		return m, nil
	case waitedMsg:
		if msg.w.left {
			return m, nil
		}
		if m.waiting == msg.w {
			m.waiting = nil
		}
		if b, ok := msg.msg.(tea.BatchMsg); ok {
			return m, tea.Batch(b...)
		}
		return m.update(msg.msg)

	case memoryEditorMsg:
		if m.memoryPanel != nil && msg.err != nil {
			m.memoryPanel.problem = m.errText(msg.err, "")
		} else if m.memoryPanel != nil && msg.path != "" {
			m.memoryPanel = nil
			m.history = append(m.history, m.styles.dim.Render("  Opened "+stripANSI(msg.path))+"\n\n")
		}
		return m, nil
	case tea.KeyMsg:
		escs := false
		if msg.Type == tea.KeyEsc {
			escs, msg.Alt = msg.Alt, false // two fast Escs that came as one
		}
		m.freshKeys()
		bound := false // keybindings.json gave the key an action: not vim's
		if len(m.keymap) > 0 {
			var cmd tea.Cmd
			var done bool
			if msg, bound, cmd, done = m.boundKey(msg); done {
				return m, cmd
			}
		}
		if msg.Type == tea.KeyEnter && msg.Alt { // also Shift+Enter
			msg = tea.KeyMsg{Type: tea.KeyCtrlJ}
		}
		if cmd, ok := m.selectionKey(msg); ok {
			return m, cmd
		}
		key := msg.String()
		if v := m.visits(); key == "ctrl+z" && m.opts.Attached && v != nil && v.Home != nil && m.overlay == nil {
			return m, m.openAgentHub()
		}
		if key == "ctrl+z" && m.opts.Attached {
			m.closeStream()
			return m, tea.Quit
		}
		if key == "ctrl+z" && canSuspend {
			return m, m.suspend()
		}
		if m.showHelp && key != "?" && key != "esc" {
			m.showHelp = false
		}
		if cmd, ok := m.stoppedKey(key); ok {
			return m, cmd
		}
		if !m.chordAt.IsZero() && time.Since(m.chordAt) > chordWait {
			m.chordX, m.chordAt = false, time.Time{}
		}
		chord := m.chordX
		if key != "ctrl+k" && key != "ctrl+s" && key != "ctrl+x" {
			m.chordX = false
		}
		if m.overlay != nil {
			return m, m.handleHubKey(msg)
		}
		if key == "ctrl+r" {
			if cmd, ok := m.retryPanel(); ok {
				return m, cmd
			}
		}
		if p, ok := m.openPanel(); ok && !m.typedPastRewind(msg) {
			if m.strayInPanel(msg) {
				return m, nil
			}
			return m, p.key(m, msg)
		}
		// A question comes after whatever else takes the keys (question_wait.go).
		if m.question != nil && !m.questionWaits() {
			if cmd, done := m.questionKey(msg); done {
				return m, cmd
			}
		}
		if m.find != nil {
			if cmd, handled := m.handleSearchKey(msg); handled {
				return m, cmd
			}
		}
		if m.planBeside() {
			if cmd, ok := m.planKey(msg); ok {
				return m, cmd
			}
		} else if m.sideShown() {
			if cmd, ok := m.sideKey(key, chord); ok {
				return m, cmd
			}
		}
		if key == "ctrl+f" {
			return m, m.openSearch("")
		}
		// Input history search and the external editor (PRD-051).
		if m.histSearch != nil {
			return m, m.handleHistorySearchKey(msg)
		}
		if key == "ctrl+r" && !m.menuOpen && !m.mentionOpen {
			m.openHistorySearch()
			return m, nil
		}
		if key == "ctrl+g" && !m.menuOpen && !m.mentionOpen {
			return m, m.openExternalEditor()
		}
		if cmd, ok := m.promptKey(key, chord); ok {
			return m, cmd
		}
		if m.bgFocus {
			switch msg.String() {
			case "enter":
				return m, m.openBackground()
			case "up", "esc":
				m.bgFocus = false
				return m, nil
			case "down":
				m.bgFocus = false // on to the agent panel, below
			default:
				m.bgFocus = false
			}
		}
		if msg.String() == "ctrl+b" && m.viewKey != "" {
			// The screen shows the viewed agent: ctrl+b acts on its shell.
			if cmd, ok := m.backgroundAgentShell(); ok {
				return m, cmd
			}
		} else if msg.String() == "ctrl+b" && m.commandRuns() {
			return m, m.backgroundNow()
		}
		if m.panelFocus {
			if cmd, ok := m.handlePanelKey(key); ok {
				return m, cmd
			}
		}
		if m.vim != nil && !msg.Paste && !bound {
			next, cmd, done := m.vimKey(msg)
			if done {
				return m, cmd
			}
			msg, key = next, next.String()
		}
		// A bracketed paste stays in the prompt, as in Claude Code: short
		// text as typed (line breaks kept), long text as one
		// "[Pasted text #N +K lines]" token; nothing is sent until Enter.
		m.noteInput(msg, time.Now())
		if msg.Paste {
			mark := m.markFiles(string(msg.Runes))
			if m.handlePaste(string(msg.Runes)) {
				return m, mark
			}
			if mark != nil {
				return m, tea.Batch(m.typeText(msg.Runes), mark)
			}
		}
		if !m.menuOpen && !m.mentionOpen && (m.skipKeyword(key) || m.pasteTokenKey(key) || m.rowKey(key)) {
			return m, nil
		}
		if cmd, ok := m.handleShellKey(key); ok {
			return m, cmd
		}
		if m.argumentKey(key) {
			return m, nil
		}
		if systemClipboard.pasteKey(key) {
			return m, m.pasteClipboard()
		}
		if key == "enter" && m.pasting {
			return m, nil // the picture belongs to this prompt
		}
		switch msg.String() {
		case "ctrl+c":
			if m.question != nil && m.hasDraft() {
				m.clearDraft() // the turn goes on: the question can be answered now
				return m, nil
			}
			if m.shellRunning {
				m.interruptShell()
				return m, nil
			}
			if m.running && m.opts.Attached && m.viewKey == "" {
				// An attached session (onlybash attach, or -c / --resume on
				// a background session) is detached by ctrl+c twice, not
				// stopped: its turn keeps running in the daemon. Esc
				// still interrupts it.
				m.detachArmed = true
				return m, m.confirmExit(false)
			}
			if m.running {
				// ctrl+c stops the turn, on the server as well; queued
				// input then goes as the next turn. (ctrl+x ctrl+s sends
				// the queue into the running turn without cancelling it.)
				return m, m.interrupt()
			}
			// As in Claude Code: ctrl+c on a prompt with text clears it
			// (the text goes to ↑ history) and arms exit; on an empty prompt
			// it arms exit and says so in the footer; a second one within
			// exitWindow quits.
			if raw := m.composedInput(); raw != "" {
				if m.shellMode {
					raw = "!" + raw
				}
				m.recordInput(raw)
				m.input.Reset()
				m.pasteHead, m.pasteTail = nil, nil
				m.menuOpen, m.mentionOpen = false, false
			} else if m.leaveLimit() || m.leaveGoalRetry() {
				return m, nil
			}
			return m, m.confirmExit(false)
		case "ctrl+d":
			if m.input.Value() == "" {
				m.detachArmed = false
				return m, m.confirmExit(true)
			}
		case "ctrl+l":
			return m, tea.ClearScreen // draws it again; /clear starts anew
		case "tab":
			// Tab completes the highlighted slash command, replacing only the
			// /token the caret is in (mid-prompt completion, as Claude Code).
			if m.menuOpen {
				if cmd, ok := selectedSlash(m.menuFilter(), max(0, m.menuSel), m.skillCmds...); ok {
					if _, start, end, tok := slashToken(m.input.Value(), m.input.Position()); tok {
						val, caret := acceptSlashToken(m.input.Value(), start, end, cmd.Name, true)
						m.editRow(val, caret)
						m.menuOpen = false
						m.openArguments()
					}
					return m, nil
				}
			}
			// Tab also accepts the highlighted @mention, as in Claude Code:
			// the picker works after a command (/goal @repo) and mid-prompt.
			if m.mentionOpen {
				if token, ok := m.selectedMention(); ok {
					m.takeMention(token)
					m.mentionOpen = strings.HasPrefix(m.input.Value(), cdPrefix) // on to the folders in it
					m.mentionSel = 0
					return m, nil
				}
			}
			if m.takeSuggestion() {
				return m, nil
			}
		case "right":
			if m.takeSuggestion() {
				return m, nil
			}
		case "ctrl+x":
			m.startChord()
			return m, nil
		case "ctrl+s":
			if m.chordX {
				m.chordX = false
				if m.viewKey != "" {
					// Viewing an agent: its queued prompts were already posted
					// to the child's turn; move the child's running command
					// to the background so it reads them right away.
					if cmd, ok := m.backgroundAgentShell(); ok {
						return m, cmd
					}
					return m, nil
				}
				if m.running && len(m.queued)+len(m.posted) > 0 {
					return m, m.sendQueuedNow()
				}
				return m, nil
			}
			m.toggleDraftStash()
			return m, nil
		case "ctrl+k":
			if m.chordX {
				m.chordX = false
				return m, m.stopAll()
			}
		case "left":
			// ← on an empty prompt opens the agent hub, like the reference.
			if m.input.Value() == "" && !m.menuOpen && !m.mentionOpen {
				return m, m.openAgentHub()
			}
		case "shift+tab":
			// Claude Code's permission modes; a running turn follows at
			// its next tool call.
			cmd := m.cyclePermission()
			return m, cmd
		case "?":
			if m.input.Value() == "" && len(m.pasteHead) == 0 && len(m.pasteTail) == 0 {
				m.showHelp = !m.showHelp
				return m, nil
			}
		case "esc":
			if m.menuOpen {
				m.menuOpen = false
				return m, nil
			}
			if m.showHelp {
				m.showHelp = false
				return m, nil
			}
			if m.leaveWait() {
				return m, nil
			}
			// Viewing an agent: esc stops it while it works, otherwise
			// returns to main. On main, esc interrupts the running turn.
			if e := m.viewedEntry(); e != nil {
				if e.live() && e.TaskID != "" {
					m.dropQuestion(e.activeTask())
					return m, m.stopAgent(*e)
				}
				if m.opts.AgentHub {
					// `onlybash agents` has no main conversation to
					// return to: back to the hub the session came from.
					return m, m.openAgentHub()
				}
				m.viewMain()
				return m, nil
			}
			if m.running {
				// esc stops the turn, on the server too; the queue goes
				// after it, as when main's turn is interrupted.
				return m, m.interrupt()
			}
			if m.leaveLimit() || m.leaveGoalRetry() {
				return m, nil
			}
			if cmd, done := m.endLoop(); done {
				return m, cmd
			}
			return m, m.escAgain(escs)
		case "up":
			if m.takeBack() {
				return m, nil
			}
			if m.mentionOpen {
				if m.mentionSel > 0 {
					m.mentionSel--
				}
				return m, nil
			}
			if m.menuOpen {
				if m.menuSel > 0 {
					m.menuSel--
				}
				return m, nil
			}
			// In a prompt of several lines ↑ moves up a line; on the first
			// line it recalls earlier input, as in Claude Code.
			if m.rowUp() {
				return m, nil
			}
			// ↑ recalls earlier input (Claude Code's history); with none,
			// it scrolls. The wheel and PgUp scroll the conversation.
			if m.historyUp() {
				return m, nil
			}
			m.scrollBy(1)
			if cmd := m.maybeLoadEarlier(); cmd != nil {
				return m, cmd
			}
		case "pgup", "pgdown", "ctrl+pgup", "ctrl+pgdown", "ctrl+home", "ctrl+end", "ctrl+shift+up", "ctrl+shift+down":
			cmd, _ := m.scrollKey(msg)
			return m, cmd
		case "down":
			// ↓ moves down a line of a prompt of several lines first.
			if !m.menuOpen && !m.mentionOpen && m.rowDown() {
				return m, nil
			}
			// While ↑ shows earlier input, ↓ steps back toward the draft.
			if m.histPos >= 0 && !m.menuOpen && !m.mentionOpen && m.historyDown() {
				return m, nil
			}
			// ↓ on an empty prompt focuses the background count first, as
			// Claude Code's "↓ to manage".
			if !m.menuOpen && !m.mentionOpen && m.input.Value() == "" && len(m.pasteHead) == 0 && m.scroll == 0 && !m.bgFocus && len(m.backgroundShells()) > 0 && !m.panelFocus {
				m.bgFocus = true
				return m, nil
			}
			// ↓ on an empty prompt at the bottom focuses the agent panel.
			if !m.menuOpen && !m.mentionOpen && m.input.Value() == "" && len(m.pasteHead) == 0 && m.scroll == 0 && len(m.panelRows()) > 0 {
				m.panelFocus = true
				m.selectRow(0)
				for i, r := range m.panelRows() {
					if e := m.rowEntry(r); e != nil && m.viewKey != "" && (e.TaskID == m.viewKey || r.entry == -2) {
						m.selectRow(i)
					}
				}
				return m, nil
			}
			if m.mentionOpen {
				if n := len(m.mentionTargets(m.mentionToken())); m.mentionSel < n-1 {
					m.mentionSel++
				}
				return m, nil
			}
			if m.menuOpen {
				if m.menuSel < len(filterSlash(m.menuFilter(), m.skillCmds...))-1 {
					m.menuSel++
				}
				return m, nil
			}
			m.scrollBy(-1)
		case "enter":
			if m.mentionOpen && strings.HasPrefix(m.input.Value(), cdPrefix) {
				m.mentionOpen = false // Enter goes there; Tab completes
			}
			if m.mentionOpen {
				if token, ok := m.selectedMention(); ok {
					m.takeMention(token)
					m.mentionOpen = false
					m.mentionSel = 0
					return m, nil
				}
				m.mentionOpen = false // nothing matches: Enter submits the text
			}
			if m.menuOpen {
				if cmd, ok := selectedSlash(m.menuFilter(), m.menuSel, m.skillCmds...); ok && !m.typedInFull(&cmd) {
					if !m.enterMarked(cmd.Name) {
						return m, nil
					}
				}
				m.menuOpen = false // typed in full, or no row is marked: Enter submits the text
			}
			// Nothing is sent that the person could not see.
			if m.cleanDraft() {
				return m, nil
			}
			// History keeps the paste tokens, as Claude Code's does; what
			// is sent has them swapped for the pasted text.
			raw := m.composedInput()
			text := m.expandPastes(raw)
			if text != "" {
				m.follow() // what was sent is seen, and its answer
			}
			m.keepKeyword(text)
			if m.shellMode {
				m.recordInput("!" + raw)
			} else {
				m.recordInput(raw)
			}
			if m.confirmRestart && !m.shellMode {
				m.input.Reset()
				m.pasteHead, m.pasteTail = nil, nil
				return m, m.answerRestart(text)
			}
			if m.confirmSchedule != nil && !m.shellMode {
				m.input.Reset()
				m.pasteHead, m.pasteTail = nil, nil
				return m, m.answerSchedule(text)
			}
			if m.flow != nil && m.flow.confirmCancel && !m.shellMode {
				m.input.Reset()
				m.pasteHead, m.pasteTail = nil, nil
				return m, m.confirmFlowCancel(text)
			}
			if !m.shellMode && text == "/goal" && !hasCommand(m.skillCmds, text) {
				m.input.Reset()
				m.pasteHead, m.pasteTail = nil, nil
				return m, m.goalCommand("")
			}
			if (m.running || m.compacting) && m.viewKey == "" && !m.shellMode {
				// /goal acts at once too: clear or replace the goal
				// during the turn, as Claude Code does.
				if name, args, ok := m.slashLine(text); ok && !hasCommand(m.skillCmds, name) && (immediateCommand(name) || name == "/plan" && args == "open" || name == "/goal" || name == "/goal-max") {
					m.input.Reset()
					m.pasteHead, m.pasteTail = nil, nil
					m.menuOpen = false
					return m, m.execCommandArgs(name, args)
				}
			}
			if !m.shellMode && m.unknownCommand(text) {
				m.input.Reset()
				m.pasteHead, m.pasteTail = nil, nil
				return m, m.lookUpCommand(text)
			}
			if (m.running || m.compacting) && m.viewKey == "" && text != "" {
				if m.shellMode {
					text = "!" + text
					m.leaveShellMode()
				}
				m.enqueue(text)
				return m, m.postToTurn(text)
			}
			// Shell mode, or a line pasted as "!cmd": run it locally.
			if command, ok := m.shellLine(text); ok {
				if command == "" || m.running || m.shellRunning {
					return m, nil
				}
				m.input.Reset()
				m.pasteHead, m.pasteTail = nil, nil
				m.leaveShellMode()
				if e := m.openedSession(); e != nil {
					m.viewReply("!"+command, notHereText("!", e.SessionID), true)
					return m, nil
				}
				return m, m.startShell(command)
			}
			// A command typed with arguments ("/compact focus on X") closes
			// the menu, so it is recognised here; so is one whose menu was
			// closed (esc, a trailing space): it must never reach the model
			// as a prompt.
			if name, args, ok := m.slashLine(text); ok {
				m.input.Reset()
				m.pasteHead, m.pasteTail = nil, nil
				return m, m.execCommandArgs(name, args)
			}
			// While an agent is viewed, typed text goes to that agent.
			if e := m.viewedEntry(); e != nil && text != "" {
				if m.brings(text) {
					m.pictureNotice(i18n.T("A pasted picture or file goes to the main conversation only; esc returns to it"))
					return m, nil
				}
				m.input.Reset()
				m.pasteHead, m.pasteTail = nil, nil
				if g := m.viewDrive; g != nil && g.session == e.SessionID {
					g.paused = false // a message resumes a paused goal
				}
				// A subagent that is still working takes the message at its
				// next tool boundary, exactly as the main conversation does:
				// post it to the child's running turn. Only when nothing is
				// running there does it become a new follow-up task.
				if e.live() && e.SessionID != "" {
					if cmd := m.postToAgentTurn(e.SessionID, text); cmd != nil {
						return m, cmd
					}
				}
				return m, m.sendToAgent(*e, text)
			}
			if w := m.limitWaiting(); text == "" && w != nil && w.asks && !m.running {
				return m, m.goOnAfterLimit(w)
			}
			if text == "" || m.running {
				return m, nil
			}
			m.interrupts = 0
			m.input.Reset()
			m.pasteHead, m.pasteTail = nil, nil
			if m.goal != nil {
				m.goal.paused = false // a message resumes a paused goal
			}
			m.addSent(text)
			m.startTurn()
			// A message while the goal-max is paused resumes it after
			// this turn (023 §5).
			return m, tea.Batch(m.submitTyped(text), m.resumeFlowAfterPrompt())
		}

	case shellDoneMsg:
		return m, m.finishShell(msg)

	case shellsMsg:
		return m, m.applyShells(msg)
	case teamTasksMsg:
		m.applyTeamTasks(msg)
		return m, nil

	case goalCheckedMsg:
		return m, m.applyGoalCheck(msg)
	case goalSyncedMsg:
		m.applyGoalSynced(msg)
		return m, nil
	case openReadyMsg:
		return m, m.applyOpenReady(msg)
	case openAnswerMsg:
		return m, m.applyOpenAnswer(msg)
	case openLeftMsg:
		return m, m.applyOpenLeft(msg)
	case goalKeptMsg:
		return m, m.applyGoalKept(msg)
	case goalRemoteMsg:
		m.applyRemoteGoal(msg)
		return m, m.offerGoal()
	case takeGoalMsg:
		return m, m.takeGoal(msg)
	case goalRetryMsg:
		return m, m.applyGoalRetry(msg)

	case serverWakesMsg:
		m.serverWakes = msg.on
		return m, nil

	case shellsTickMsg:
		m.shellPollArmed = false
		return m, m.pollShells()

	case restartInfoMsg:
		return m, m.applyRestartInfo(msg)
	case *reminderState:
		m.setReminders(msg)
		return m, nil

	case fileReadMsg:
		m.fileRead(msg)
		return m, nil
	case bgMsg:
		return m, msg(m)

	case loopEndedMsg:
		return m, m.loopEnded(msg)

	case scheduleMsg:
		m.applySchedule(msg)
		return m, nil
	case daemonReboundMsg:
		return m, m.applyRebound(msg)
	case earlierLoadedMsg:
		return m, m.applyEarlier(msg)

	case transcriptLaidMsg:
		m.transcriptLaid(msg)
		return m, nil
	case transcriptMsg:
		m.applyTranscript(msg)
		return m, nil
	case externalEditorMsg:
		m.applyExternalEdit(msg)
		return m, nil

	case backMsg:
		m.isBack(msg)
		return m, nil
	case runCallsMsg:
		if m.runs != nil {
			m.runs.calls.add(msg)
		}
	case runNoteMsg:
		return m, m.ranOnRun(msg)
	case shellDetailMsg:
		if m.runs != nil && msg.id == m.runs.run {
			m.runs.got(m, msg)
		}
		if msg.err != nil && m.bg != nil && msg.id == m.bg.detail {
			m.bg.err = m.errText(msg.err, "")
		}
		if msg.err == nil && m.bg != nil && msg.shell != nil && msg.shell.ID == m.bg.detail {
			m.bg.err = ""
			if msg.appended {
				m.bg.output = mergeShellOutput(m.bg.output, msg.shell)
			} else {
				m.bg.output = msg.shell
			}
		}
		return m, nil

	case planEditedMsg:
		m.applyPlanEdit(msg)
		return m, nil

	case focusDiffMsg:
		m.takeFocusDiff(msg)
		return m, nil

	case answerSilentMsg:
		return m, m.answerSilent(msg)

	case questionAnsweredMsg:
		m.answerArrived()
		if msg.err != nil {
			m.planMove = nil
			m.history = append(m.history, m.errorLine(i18n.T("Your answer did not arrive. ")+m.errText(msg.err, "")))
		}
		return m, nil

	case autoBlocksMsg:
		m.applyAutoBlocks(msg)
		return m, nil
	case blocksApprovedMsg:
		return m, m.applyApproved(msg)
	case countdownMsg:
		m.counting = false // finishUpdate starts the next second
		return m, m.leaveQuestion()

	case animTickMsg:
		m.animScheduled = false
		if m.animationVisible() {
			m.advanceAnimation(time.Now())
		}
		return m, nil

	case searchTickMsg:
		// The debounced recompute of a large transcript: only the newest
		// tick acts, older ones were superseded by later changes.
		if f := m.find; f != nil && f.armed && f.gen == msg.gen {
			f.armed = false
			m.recomputeSearchLines(m.searchLines())
		}
		return m, nil

	case limitTickMsg:
		return m, m.lookAtLimit(msg.w, time.Now())

	case shellNotKeptMsg:
		m.history = append(m.history, m.errorLine(msg.say(m)))
		return m, nil

	case shellPathsMsg:
		m.shellAid.listed(msg)
		return m, nil

	case hostSilentMsg:
		return m, m.hostSilent(msg)

	case turnStartedMsg:
		if cmd, late := m.startedLate(msg); late {
			return m, cmd
		}
		m.clearReconnect()
		m.reconnects, m.aside.wait = 0, nil
		m.shellAid.sent()
		m.tellFiles(msg.told)
		m.takenForProgram(msg.program)
		m.taskID, m.aside.limits.task = msg.taskID, msg.taskID
		if m.startedAs = m.startSource; m.startedAs == "" {
			m.startedAs = "startup"
		}
		m.startSource, m.used = "", true
		m.rootTasks = append(m.rootTasks, msg.taskID)
		// Capture the session id so later turns continue this conversation.
		return m, tea.Batch(m.openStream(msg.taskID), m.learnSession(msg.taskID), m.ensurePolling(), m.steerIfPending(), m.pluginsElsewhere())

	case notifyOpenedMsg:
		if msg.off {
			m.notesOff = true
			return m, nil
		}
		if msg.err != nil {
			if m.notes != nil {
				m.notes.Close() // its end opens the next one
				return m, nil
			}
			m.notesOff = true
			return m, tea.Tick(30*time.Second, func(time.Time) tea.Msg { return notifyRetryMsg{} })
		}
		if m.notes != nil {
			if msg.session != m.notesFor {
				msg.stream.Close() // yet another session is on screen by now
				return m, nil
			}
			m.notes.Close()
		}
		m.notesFor = msg.session
		m.notes = msg.stream
		m.noteStart = time.Now()
		return m, tea.Batch(m.readNote(), m.refreshPermission(), m.loadReminders())

	case notifyEventMsg:
		return m, tea.Batch(m.handleNote(msg.note), m.readNote())

	case notifyEndMsg:
		// Reconnect after a pause; a dropped stream falls back to polling
		// until it is back.
		if msg.stream != nil && msg.stream != m.notes {
			return m, nil // replaced by another
		}
		m.notes = nil
		return m, tea.Tick(2*time.Second, func(time.Time) tea.Msg { return notifyReconnectMsg{} })

	case notifyRetryMsg:
		m.notesOff = false
		return m, m.openNotes()

	case viewersGoneMsg:
		m.applyViewersGone(msg)
		return m, m.fetchGoal(m.sessionID)

	case notifyReconnectMsg:
		return m, m.openNotes()

	case notifyDebounceMsg:
		return m, m.applyDebouncedNote()

	case notifyTickMsg:
		// Reconciliation on the push path: refresh what is visible, slowly.
		if !m.needsPolling() {
			m.polling = false // the next turn starts it again
			return m, nil
		}
		cmds := []tea.Cmd{notifyPollTick(), m.loadSubagents(), m.loadHub(true)}
		if e := m.viewedEntry(); e != nil && (e.live() || m.view == nil || m.view.loading || m.view.replay.unsettled() || m.view.err != nil) {
			cmds = append(cmds, m.loadView())
		}
		return m, tea.Batch(cmds...)

	case inboxTickMsg:
		if m.notes != nil {
			if m.running {
				// Also tells the server that this terminal is still there.
				return m, tea.Batch(m.loadSubagents(), m.scheduleInboxSlow())
			}
			// Push notifications cover the inbox; keep a slow safety check.
			return m, tea.Batch(m.checkInbox(), m.scheduleInboxSlow())
		}
		return m, tea.Batch(m.checkInbox(), scheduleInbox())

	case inboxMsg:
		return m, m.applyInbox(msg.task)

	case sessionNoticeMsg:
		if msg.ev.SessionID == m.sessionID {
			m.showSessionNotice(msg.ev)
		}
		return m, nil

	case startFlowAtLaunch, flowStartedMsg, flowFoundMsg, flowEventsMsg, flowGoalsMsg, flowRunMsg, flowOpMsg, flowRetryMsg, flowWaitMsg:
		return m.updateFlow(msg)

	case viewPermissionMsg:
		m.applyViewPermission(msg)
		return m, nil

	case stoppedMsg:
		return m, m.applyStopped(&msg)

	case *cdAnswerMsg:
		return m, m.applyCd(msg)
	case sandboxReadyMsg:
		m.applySandboxReady(msg)
		return m, nil
	case agentsListedMsg:
		m.applyAgentsListed(&msg)
		return m, nil

	case backgroundedMsg:
		m.backgrounded = &BackgroundedError{SessionID: msg.sessionID, Title: msg.title}
		m.closeStream()
		return m, tea.Quit

	case streamOpenedMsg:
		if !m.running || (msg.taskID != "" && msg.taskID != m.taskID) {
			// A late open after the turn was interrupted or ended, or for
			// a task this view moved on from.
			if msg.stream != nil {
				msg.stream.Close()
			}
			if msg.cancel != nil {
				msg.cancel()
			}
			return m, nil
		}
		m.stream = msg.stream
		m.cancel = msg.cancel
		m.reconnects, m.aside.wait = 0, nil
		m.clearReconnect()
		return m, m.readEvent()

	case streamReconnectFailedMsg:
		if msg.taskID != "" && msg.taskID != m.taskID {
			return m, nil
		}
		if !m.running {
			return m, nil
		}
		return m.reconnectOrFinish(msg.err)

	case sessionLearnedMsg:
		if msg.taskID == m.taskID && msg.sessionID != "" {
			m.sessionID = msg.sessionID
			if t := m.pendingTitle; t != "" && m.opts.Client != nil {
				m.pendingTitle = ""
				return m, tea.Batch(m.saveTitle(m.sessionID, t), m.steerIfPending())
			}
			if cmd := m.steerIfPending(); cmd != nil {
				return m, cmd
			}
		}
		return m, nil

	case subagentsLoadedMsg:
		m.loading = false
		if msg.conv != m.conv {
			return m, nil
		}
		for k, v := range msg.names {
			m.agentNames[k] = v
		}
		if msg.err == nil || len(msg.entries) > 0 {
			m.mergeSubagents(msg.entries)
		}
		m.openAgentQuestion()
		return m, tea.Batch(m.wakeForAgents(), loadAgain(m))

	case agentPollMsg:
		if !m.needsPolling() {
			// One last count once everything settles; child sessions
			// close just after their tasks finish.
			m.polling = false
			if m.overlay != nil {
				return m, m.loadHub(true)
			}
			return m, m.loadHub(true)
		}
		next := agentPollTick()
		if m.notes != nil && m.notes.Status == 200 {
			// Push notifications drive refreshes; this is only the slow
			// reconciliation tick, and it refreshes the hub only when open.
			next = notifyPollTick()
		}
		cmds := []tea.Cmd{next, m.loadSubagents()}
		if m.overlay != nil || m.notes == nil || m.notes.Status != 200 {
			cmds = append(cmds, m.loadHub(true))
		}
		if e := m.viewedEntry(); e != nil && (e.live() || m.view == nil || m.view.loading || m.view.replay.unsettled() || m.view.err != nil) {
			cmds = append(cmds, m.loadView())
		}
		return m, tea.Batch(cmds...)

	case agentViewMsg:
		if msg.key == m.viewKey {
			if m.view == nil {
				m.view = &agentView{}
			}
			m.view.loading = false
			m.view.err = msg.err
			if msg.err == nil {
				m.view.entries = msg.entries
				if len(msg.tasks) > 0 {
					if m.view.replay == nil {
						m.view.replay = newAgentReplay(m)
					}
					m.view.replay.apply(msg.tasks)
					// A prompt the child's turn has now read appears in its
					// conversation; drop it from the queued block (parity with
					// main, where the user.message event does this).
					var readIDs []string
					for _, t := range msg.tasks {
						for _, ev := range t.Events {
							if ev.Type == "user.message" {
								readIDs = append(readIDs, anyStrings(ev.Data["ids"])...)
							}
						}
					}
					if len(readIDs) > 0 {
						m.clearAgentPending(readIDs)
					}
				}
				if msg.goalRead {
					m.applyRemoteGoal(goalRemoteMsg{session: msg.session, goal: msg.goal})
				}
				if e := m.viewEntry; msg.done != nil && e != nil && e.Resumed == msg.resumed {
					e.Resumed = ""
					e.State, e.Error = msg.done.State, msg.done.Error
					e.Finished = time.Now()
					if msg.done.FinishedAt != nil {
						e.Finished = *msg.done.FinishedAt
					}
				}
				return m, m.advanceViewGoal(msg.tasks)
			}
		}
		return m, nil

	case agentActionMsg:
		return m, m.applyAgentAction(msg)

	case agentPostedMsg:
		// A prompt was accepted by the viewed agent's running turn: show it
		// as queued until the child's user.message event marks it read.
		m.addAgentPending(msg.id, msg.text)
		return m, nil

	case agentFollowUpMsg:
		// The viewed subagent's turn ended before it took a mid-turn
		// message: send it as a follow-up, as typing at an idle agent does.
		if e := m.viewedEntry(); e != nil && e.SessionID == msg.sessionID {
			return m, m.sendToAgent(*e, msg.text)
		}
		return m, nil

	case withdrawnMsg:
		m.takenBack(msg)
		return m, nil
	case postResultMsg:
		m.applyPostResult(msg)
		return m, nil

	case exitDisarmMsg:
		if msg.at.Equal(m.exitArmed) {
			m.exitArmed = time.Time{}
			m.detachArmed = false
		}
		return m, nil

	case modelCatalogMsg:
		return m, m.showCatalog(msg)

	case modelSetMsg:
		if ask := client.AsksToSwitch(msg.err); ask != "" && m.picker != nil {
			m.askSwitch(&switchAsk{title: i18n.F("Change the model to %s?", msg.model), text: ask,
				keep: firstNonEmptyStr(m.picker.currentModel, m.opts.Model, i18n.T("the model")),
				yes:  func(m *model) tea.Cmd { return m.setModel(msg.provider, msg.model, msg.scope, "", true) },
				no:   func(*model) tea.Cmd { return nil }}) // back to the list
			return m, nil
		}
		for _, said := range msg.said {
			m.history = append(m.history, m.styles.dim.Render("  "+termtext.Printable(said))+"\n")
		}
		if msg.err != nil {
			if m.picker != nil {
				m.picker.failed = i18n.T("Could not switch. ") + m.errText(msg.err, i18n.T("press enter."))
			}
			return m, nil
		}
		effort := m.picker.pickedEffort(m, msg.provider, msg.model)
		m.picker = nil
		// A short notification, not a transcript line: the switch shows above
		// the prompt for a few seconds and the conversation stays clean.
		notice := i18n.F("Set model to %s (%s)", msg.model, msg.provider)
		if msg.scope == modelScopeSession {
			notice += i18n.T(" · this session only")
		} else {
			notice += i18n.T(" · default for new sessions")
		}
		m.toast, m.toastUntil = notice, time.Now().Add(4*time.Second)
		// The conversation the picker targeted: the main one updates its
		// labels; a viewed session's entry takes the new model (so /status
		// and the next /model see it).
		mainTarget := msg.target == "" || msg.target == m.sessionID
		if mainTarget {
			m.opts.Model, m.provider = msg.model, msg.provider
			m.aside.limits.wait = nil // another model may answer now
			if msg.target == "" {
				m.modelFrom = "" // chosen for the conversation to come
			}
			m.toast += m.takeEffort(effort, msg.scope)
		} else {
			if m.viewEntry != nil && m.viewEntry.SessionID == msg.target {
				m.viewEntry.Model, m.viewEntry.Provider = msg.model, msg.provider
			}
			for i := range m.subagents {
				if m.subagents[i].SessionID == msg.target && m.subagents[i].HubSession {
					m.subagents[i].Model, m.subagents[i].Provider = msg.model, msg.provider
				}
			}
		}
		if msg.saveErr != nil {
			m.history = append(m.history, m.errorLine(i18n.T("Could not save the default for new conversations: ")+msg.saveErr.Error()))
		}
		return m, nil

	case agentHubLoadedMsg:
		m.hubLoading = false
		for k, v := range msg.names {
			m.agentNames[k] = v
		}
		if msg.err == nil {
			m.agents = liveSessionCount(msg.sessions) // badge and hub agree
			m.remoteAgents, m.remoteHost = liveRemoteCount(msg.sessions)
		}
		if msg.refresh && m.overlay == nil {
			return m, nil // a background count refresh
		}
		if m.overlay == nil {
			m.overlay = &overlayState{hubPreferences: m.hubPreferences}
		}
		var notices tea.Cmd
		o := m.overlay
		o.err, o.loaded = msg.err, o.loaded || msg.err == nil
		if msg.err == nil {
			for i := range msg.sessions {
				// The fetch resolved the names it did not know; the cache
				// fills the rest without leaving the model.
				if msg.sessions[i].Host == "" && msg.sessions[i].Name == "" {
					msg.sessions[i].Name = m.agentNames[msg.sessions[i].AgentID]
				}
			}
			var selected string
			flat := o.flat()
			if o.sel < len(flat) {
				selected = o.sessions[flat[o.sel]].SessionID
			}
			if !msg.refresh || o.loaded {
				notices = m.hubNotices(o.sessions, msg.sessions)
			}
			o.sessions = msg.sessions
			m.titleCurrentRow(o.sessions)
			o.selectSession(selected)
		}
		return m, tea.Batch(m.ensurePolling(), notices)

	case hubRefreshMsg:
		return m, m.loadHub(true)

	case spelledMsg:
		m.spelled(msg)
	case suggestedFilesMsg:
		m.suggest.running = false
		m.suggest.query, m.suggest.files = msg.query, msg.files
		if n := len(m.mentionTargets(m.mentionToken())); m.mentionSel >= n {
			m.mentionSel = 0
		}
		return m, nil

	case agentsLoadedMsg:
		// The command goroutine did the scans (PRD-006); Update only
		// assigns. /add-dir since the scan already refreshed the
		// repositories from the newer list, so a stale scan keeps them.
		m.knownAgents = msg.agents
		m.files = msg.files
		if msg.addDirs == len(m.opts.AddDirs) {
			m.repos = msg.repos
		}
		return m, nil

	case eventMsg:
		if msg.ev.TaskID != "" && msg.ev.TaskID != m.taskID {
			return m, nil
		}
		// After a reconnect the server may resend the last event: the
		// sequence says whether it is new. events.gap is synthetic (it
		// carries the oldest retained sequence, not a delivered one).
		if msg.ev.Seq != 0 && msg.ev.Type != "events.gap" {
			if msg.ev.Seq <= m.streamSeq {
				return m, nil
			}
			m.streamSeq = msg.ev.Seq
		}
		if msg.ev.SessionID != "" {
			m.sessionID = msg.ev.SessionID
		}
		return m.handleEvent(msg.ev)

	case statusKnownMsg:
		if m.tab != nil {
			m.tab.protocol = true
		}
		return m, nil
	case spendingMsg:
		m.showSpending(msg)
		return m, nil
	case retriesMsg:
		if m.info != nil {
			m.info.retries = msg.retries
		}
		return m, nil
	case sessionSocketMsg:
		if m.sockets == nil {
			m.sockets = map[string]string{}
		}
		m.sockets[msg.session] = msg.addr
		return m, nil
	case resultMsg:
		if msg.final != nil && msg.final.TaskID != "" && msg.final.TaskID != m.taskID {
			return m, nil
		}
		ended := m.taskID
		m.finishTurn(msg.final, msg.res, msg.err)
		m.showGoalLast()
		var offer tea.Cmd
		if (m.turnBlocked || m.agentBlocked) && msg.err == nil {
			offer = m.loadAutoBlocks(true)
		}
		return m, tea.Batch(offer, m.loadHub(true), m.loadSubagents(), m.ensurePolling(), m.pollShells(), m.afterTurnGoal(msg.err), m.flowTurnEnded(ended), m.applyAskedStatus())

	case postResultsMsg:
		// Put refused posts back in queue order (each prepends itself).
		for i := len(msg.results) - 1; i >= 0; i-- {
			m.applyPostResult(msg.results[i])
		}
		return m, nil
	case permissionPushedMsg:
		return m, m.permissionPushed(msg)
	case permissionAgainMsg:
		return m, m.pushPermissionAgain(msg)
	case interruptFailMsg:
		// The local view already says interrupted; telling the operator the
		// server could not stop it keeps the two from diverging silently.
		m.history = append(m.history, m.errorLine(i18n.T("The turn may still run: it could not be stopped. ")+m.errText(msg.err, "")))
		return m, nil
	case idleDueMsg:
		return m, m.compactIdle(msg, time.Now())
	case idleFailedMsg:
		m.compacting, m.notify.turnEnd = false, turnStopped // no notice
		m.addFailedCompact(msg.err)
		return m, nil
	case compactDoneMsg:
		m.addSessionCost(msg.res.CostUSD)
		m.sessTokens += msg.res.Tokens
		m.compacting = false
		m.ctxPercent = 0
		if m.compactedIdle(&msg) {
			return m, nil
		}
		m.history = append(m.history, m.styles.dim.Render(i18n.F(
			"✻ Conversation compacted · %s → %s tokens of messages · the next turn starts from the summary",
			humanTokens(int64(msg.res.TokensBefore)), humanTokens(int64(msg.res.TokensAfter))))+"\n\n")
		for _, s := range msg.res.HookMessages {
			m.hookNote(s)
		}
		return m, nil

	case pluginsReloadedMsg:
		return m, m.applyPluginsReloaded(msg)
	case skillsReloadedMsg:
		m.applySkillsReloaded(msg)
		return m, nil

	case pluginStagedMsg:
		return m, m.applyPluginStaged(msg)

	case pluginDoneMsg:
		return m, m.applyPluginDone(msg)

	case launchCommand:
		return m, m.runCommandLine(m.opts.InitialPrompt)
	case commandLookedUpMsg:
		return m, m.applyLookedUp(msg)
	case skillsLoadedMsg:
		m.applySkills(msg)
		return m, nil

	case mcpLoadedMsg:
		m.applyMCP(msg)
		return m, m.mcpAgain(msg)

	case hooksLoadedMsg:
		m.applyHooks(msg)
		return m, nil

	case loginMsg:
		cmd := m.applyLogin(msg)
		return m, cmd

	case callSignInMsg:
		m.applyCallSignIn(msg)
		return m, nil

	case mcpAuthMsg:
		if m.mcpPanel != nil {
			m.mcpPanel.loading, m.mcpPanel.busy = false, ""
			if msg.err != nil {
				// Loading again would wipe the reason before it is read.
				m.mcpPanel.err = mcpAuthErrText(msg, i18n.T(" Choose Sign in to try again."))
				return m, nil
			} else {
				said := i18n.F("Signed out of %s", msg.name)
				if msg.signIn {
					said = i18n.F("Signed in to %s", msg.name)
				}
				m.mcpPanel.err = ""
				m.mcpPanel.page = ""
				if msg.secret { // the toast is behind the panel
					m.history = append(m.history, "  "+m.styles.dim.Render(i18n.F("Signed out of %s. Its client secret is deleted too: to sign in again, remove the server and add it with --client-secret.", shownText(msg.name)))+"\n\n")
				}
				m.toast, m.toastUntil = said, time.Now().Add(4*time.Second)
			}
		}
		return m, m.loadMCP(true, false)

	case asideMsg:
		m.applyAside(msg)
		return m, nil
	case recapDueMsg:
		return m, m.sendRecap(msg)
	case paidMsg:
		return m, m.applyPaid(msg)
	case sideAnswerMsg:
		m.asidePaid()
		if msg.to != nil {
			m.sideAnswered(msg)
			return m, nil
		}
		text, failed := msg.text, msg.err != nil
		if msg.command == "/recap" && !failed {
			text, m.aside.recapped = runtime.ClipRecap(text), m.turn // none by itself right after it
		}
		if failed {
			text = m.errText(msg.err, msg.command)
		}
		n := len(m.history)
		m.sessionReply(msg.command, text, failed)
		if !failed && !m.opts.Plain && m.opts.ScreenReader == "" && strings.HasPrefix(msg.command, "/btw") {
			m.history[len(m.history)-1] = RenderAssistant(&m.opts, text, flowWidth) + "\n"
		}
		if msg.at >= 0 && msg.at+2 <= n && strings.Contains(stripANSI(m.history[msg.at]), strings.Fields(msg.command)[0]) {
			// Put the answer where "asking aside…" was.
			m.history = append(append(m.history[:msg.at:msg.at], m.history[n:]...), m.history[msg.at+2:n]...)
		}
		return m, nil
	case themeTickMsg:
		return m, m.themeTick(msg)
	case backgroundMsg:
		if lightTerminal.Swap(msg.light) != msg.light {
			m.reloadTheme()
		}
		return m, m.nextBackground()
	case statusLineMsg, statusDueMsg, statusTimerMsg, statusPRMsg, surroundingsMsg:
		return m, m.statusMessage(msg)
	case rewindPreviewMsg:
		if m.running {
			m.toast = ""
			m.sessionReply(msg.sheet.command, i18n.T("Wait for the turn to finish before rewinding."), true)
			return m, nil
		}
		m.rewindPanel, m.panelFocus, m.toast = msg.sheet, false, ""
		return m, nil
	case diffReadMsg:
		return m, m.diffRead(msg)
	case rewindFilesMsg:
		m.rewindPanel, m.toast = nil, ""
		if msg.err != nil {
			m.sessionReply(msg.command, m.errText(msg.err, msg.command), true)
			return m, nil
		}
		if msg.session != "" {
			m.restoredIn = msg.session
		}
		m.sessionReply(msg.command, msg.text, msg.failed)
		return m, nil
	case rewoundMsg:
		m.rewindPanel, m.toast = nil, ""
		m.countSummary(&msg)
		switch {
		case msg.err != nil:
			m.sessionReply(msg.command, m.errText(msg.err, msg.command), true)
		case msg.command == "/rewind": // no number: the list
			m.openRewindList(msg.list, msg.filesNo)
		default:
			if msg.fresh {
				m.sessionID = ""
			}
			m.side.stale = true // files may be restored
			m.answers, m.ctxUsed, m.ctxPercent = nil, 0, 0
			m.answered = nil // how much of the cache the shorter one keeps is not known
			m.history, m.scroll = []string{headerMarker}, 0
			m.focusResumed(msg.entries)
			if len(msg.entries) > 0 {
				m.history = append(m.history, renderTranscriptEntries(&m.opts, m.styles, msg.entries, flowWidth))
			}
			m.rewound, m.aside.limits.wait = msg.target, nil
			if strings.HasSuffix(msg.command, " both") {
				m.restoredIn = msg.target.session
			}
			note := msg.note
			if note == "" {
				note = i18n.T("Rewound the conversation to before this prompt; it is back in the input. Files the agent changed are not restored.")
			}
			if msg.prompt == "" && msg.summary == nil { // a summary or a notice, which nobody typed
				note = strings.Replace(note, i18n.T("this prompt; it is back in the input"), i18n.T("that message"), 1)
			}
			m.sessionReply(msg.command, note, false)
			if msg.keepInput {
				return m, nil
			}
			m.input.SetValue(msg.prompt)
			m.notePaste("restored: " + withoutRead(msg.prompt, msg.files)) // it may be a message from elsewhere
			m.input.CursorEnd()
		}
		return m, nil
	case resumeListMsg:
		return m, m.openResumePicker(msg)
	case resumeSearchMsg, resumeArchiveMsg, resumeNewsMsg:
		return m, m.updateResumePicker(msg)
	case resumedMsg:
		if msg.err != nil {
			m.sessionReply(msg.command, m.errText(msg.err, msg.command), true)
			return m, nil
		}
		ended := m.endConversation("resume")
		note, had := KeptNote(msg.flags, m.ownFlags()), m.opts.kept().Own != nil
		m.takeFlags(msg.flags)
		m.startSource = "resume"
		m.leaveConversation()
		m.previous, m.modelFrom, m.pendingTitle = "", "", ""
		m.sessionID, m.opts.SessionTitle, m.titleAuto, m.opts.InWorktree = msg.id, msg.title, msg.auto, msg.tree
		m.opts.MainAgent = msg.mainAgent
		back := m.enterConversation()
		if msg.earlier > 0 && len(msg.entries) > 0 {
			m.earlierAt = len(m.history)
			m.history = append(m.history, earlierRow(m.styles, msg.earlier))
		}
		if len(msg.entries) > 0 {
			m.history = append(m.history, renderTranscriptEntries(&m.opts, m.styles, msg.entries, flowWidth))
		}
		m.focusResumed(msg.entries)
		m.startEarlier(msg.entries, msg.earlier)
		text := i18n.F("Resumed %q (%s).", firstNonEmptyStr(msg.title, i18n.T("conversation")), msg.id)
		if note != "" {
			text += "\n" + note
		} else if had && msg.flags == nil {
			text += "\n" + i18n.T("The flags of this terminal apply again.")
		}
		m.sessionReply(msg.command, text, false)
		// It continues in this terminal's mode, as in Claude Code, or in its
		// own when that one allows less (plan stays plan).
		mode := m.opts.Permission
		if msg.mode != "" {
			mode = core.NarrowPermissionMode(mode, msg.mode)
		}
		if had || msg.flags != nil {
			back = tea.Batch(back, m.loadSkills(false))
		}
		return m, tea.Batch(back, m.choosePermission(mode), m.maybeLoadEarlier(), m.lookAtResumed(), ended)
	case resumeOldMsg:
		m.offerSummary(msg)
		return m, nil
	case sessionEndedMsg:
		for _, s := range msg.messages {
			m.hookNote(s)
		}
		return m, nil
	case branchedMsg:
		if msg.err != nil {
			m.sessionReply("/branch", i18n.T("Could not branch. ")+m.errText(msg.err, "/branch"), true)
			return m, nil
		}
		m.sessionID, m.opts.SessionTitle, m.titleAuto, m.opts.InWorktree = msg.to, msg.title, false, nil
		m.startSource, m.used = "fork", false
		m.sessionReply("/branch", i18n.F("Branched conversation. You're now in the new one (%s). Back to the original: onlybash --resume %s in a new terminal.", msg.to, msg.from), false)
		return m, nil
	case forkedMsg:
		return m, m.forked(&msg)
	case subtaskMsg:
		return m, m.subtaskStarted(&msg)
	case clearedMsg:
		if msg.conv == m.conv {
			m.history = append(m.history, m.styles.dim.Render(wrapPrompt(msg.text, flowWidth))+"\n\n")
		}
		return m, nil
	case exportDoneMsg:
		m.sessionReply(msg.command, msg.text, msg.failed)
		return m, nil
	case commandResultMsg:
		if msg.label == "compact" {
			m.compacting = false
			m.addFailedCompact(msg.err)
		}
		if msg.err != nil {
			m.history = append(m.history, m.errorLine(i18n.Look(commandFailed[msg.label])+m.errText(msg.err, "/"+msg.label)))
			return m, nil
		}
		if msg.label == "compact" {
			m.noteCompacted()
		}
		elapsed := time.Since(m.commandStart).Round(time.Second)
		// RenderAssistant emits no trailing blank line because in a turn the
		// cost line follows it. A command has no cost line, so add the blank
		// separator here or the next ❯ glues to the output.
		m.history = append(m.history,
			RenderStatusSummary(&m.opts, "Ran", elapsed, msg.label)+
				RenderAssistant(&m.opts, msg.text, flowWidth)+"\n")
		return m, nil

	case streamEndMsg:
		if msg.taskID != "" && msg.taskID != m.taskID {
			return m, nil
		}
		if m.running {
			// The task keeps running on the daemon; only this view of it
			// dropped. Resume from the last event rendered instead of
			// ending the turn.
			m.closeStream()
			return m.reconnectOrFinish(msg.err)
		}
		return m, nil

	case fileMarksMsg:
		m.applyFileMarks(msg)
		return m, nil

	case clipboardMsg:
		return m, m.applyClipboard(msg)

	case turnErrMsg:
		m.running = false
		m.notify.turnEnd = turnFailed
		m.err = msg.err
		m.history = append(m.history, m.errorLine(m.errText(msg.err, "")))
		m.pauseGoalAfterFailure(msg.err.Error())
		return m, nil
	}

	cmd := m.input.Update(msg)
	m.syncMenus()
	return m, cmd
}

// typeText inserts a burst of runes at the caret as typed text, in one
// textinput update, then refreshes the menus as typing does. The runes go
// in as a paste-flagged message so textinput's own bindings (whose String()
// match would see "end" or "up") cannot fire on the text.
func (m *model) typeText(runes []rune) tea.Cmd {
	m.showHelp = false
	m.chordX = false
	cmd := m.input.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: runes, Paste: true})
	m.syncMenus()
	return cmd
}

// burstIsText reports whether a multi-rune key burst may be inserted as text
// in one step with the same result as typing it rune by rune: no sheet,
// panel or menu is taking keys, no rune is rebound in keybindings.json, and
// it cannot start shell mode ("!") or toggle help ("?") on an empty prompt.
func (m *model) burstIsText(runes []rune) bool {
	if m.planBeside() && m.side.plan.focus {
		return false // a comment on its line
	}
	if _, open := m.openPanel(); open || m.overlay != nil || m.question != nil && !m.questionWaits() {
		return false
	}
	if m.bgFocus || m.panelFocus || m.showHelp || m.menuOpen || m.mentionOpen || m.searching() {
		return false
	}
	if m.vim != nil && !m.vimTakesText(runes) {
		return false
	}
	// Only the first rune meets an empty prompt: every printable rune is
	// inserted, so the prompt is not empty for the ones after it.
	if (runes[0] == '!' || runes[0] == '?') && m.input.Value() == "" && len(m.pasteHead) == 0 && len(m.pasteTail) == 0 {
		return false
	}
	for _, r := range runes {
		if r < ' ' || r == 0x7f {
			return false // control runes take the per-key path
		}
		if len(m.keymap) > 0 {
			if _, bound := m.binding(string(r), []string{"Chat", "Global"}); bound || m.chordKey != "" {
				return false
			}
		}
	}
	return true
}

// syncMenus opens or closes the @ and slash menus for the current input,
// after the input changed.
func (m *model) syncMenus() {
	if m.keywordOff && !hasKeyword(m.composedInput()) {
		m.keywordOff = false
	}
	// The @ menu tracks the mention token before the caret — alone, in a sentence,
	// or after a command (/goal @repo): the mention opens the picker and the
	// rows are agents, repositories, MCP servers and workspace files.
	if m.running {
		m.mentionOpen = false
	} else if tok, ok := m.openMention(); ok {
		wasOpen := m.mentionOpen
		m.mentionOpen = true
		if !wasOpen {
			m.mentionSel = 0
		}
		if n := len(m.mentionTargets(tok)); n > 0 && m.mentionSel >= n {
			m.mentionSel = n - 1
		}
	} else {
		m.mentionOpen = false
	}
	// The command menu tracks the /token under the caret, wherever it is in
	// the prompt (/goal /st in the middle of a goal, hi /st in a sentence), as
	// Claude Code completes commands mid-prompt. A slash inside a path or URL
	// does not open it.
	if _, _, _, ok := slashToken(m.input.Value(), m.input.Position()); ok && !m.mentionOpen && !m.opts.DisableSlashCommands && !m.shellMode && !m.commandAround() {
		opened := !m.menuOpen
		m.menuOpen = true
		m.markTop(opened)
	} else if m.mentionOpen {
		m.menuOpen = false
	} else {
		m.openArguments()
	}
	if m.menuOpen && !m.argumentsOpen() { // the list may be shorter than it was
		m.menuSel = min(m.menuSel, max(0, len(filterSlash(m.menuFilter(), m.skillCmds...))-1))
	}
}

// startTurn resets per-turn counters.
func (m *model) startTurn() {
	m.running = true
	m.readLimits()
	if b := m.stopped; b != nil && b.Agent != "" {
		// Offered twice: this turn may be one that nobody typed.
		if m.offered == b.ID {
			m.offeredTwice = b.ID
		} else {
			m.agentBlocked, m.offered = true, b.ID
		}
	}
	m.turnBlocked, m.stopped = false, nil
	m.hooksOf = ""
	m.notify.turnEnd = turnEndedWell
	if m.goal != nil {
		m.goal.checking = false
		m.goal.rateLimited = false
		m.goal.quotaExhausted = false
	}
	m.steerPending = false
	m.started = time.Now()
	m.animFrame = 0
	m.verb = m.opts.randomVerb()
	m.tipStart = m.started
	m.tools = 0
	m.toolNames = nil
	m.focusTurn()
	m.toolActs = nil
	m.actIndex = map[string]int{}
	if !m.teamList {
		m.todos = nil // the agent re-records its list each turn
	}
	if m.taskID != "" {
		m.lastTaskID = m.taskID
	}
	m.answer = ""
	m.follow() // a new turn follows the conversation again
	m.outChars = 0
	m.tokens = 0
	m.cost = 0
	m.taskID = ""
	m.err = nil
	m.turn++
	m.streamSeq = 0
	m.reconnects = 0
	m.reconnectRow = -1
}

// interrupt cancels the running turn, on the server too. Closing the
// stream alone only stopped this terminal watching: the task kept running
// (and spending tokens) on the daemon, so a reattach showed it still at
// work and the transcript never read "cancelled". The task is cancelled
// through the API, which records the cancellation for every terminal.
func (m *model) interrupt() tea.Cmd {
	if m.stream != nil {
		m.stream.Close()
	}
	if m.cancel != nil {
		m.cancel()
	}
	m.stream = nil
	m.cancel = nil
	m.clearReconnect()
	taskID := m.taskID
	m.dropQuestion(taskID)
	// What is on screen stays: the text so far, or the command's output.
	m.flushAnswer()
	if tail := m.liveTailBlock(); tail != "" {
		m.history = append(m.history, tail+"\n")
	}
	m.fgShell, m.liveTails = "", nil
	m.running = false
	if m.hooksOf == hooks.SessionStart { // the model has not got their context
		m.startSource = m.startedAs
	}
	m.notify.turnEnd = turnStopped
	m.interrupts++
	m.pauseGoal()
	m.history = append(m.history, stoppedMark(&m.opts))
	m.leaveHostWait()
	return m.interruptTask(taskID)
}

// interruptTask cancels a turn on the server.
func (m *model) interruptTask(taskID string) tea.Cmd {
	c := m.opts.Client
	if taskID == "" || c == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := c.Interrupt(ctx, taskID, "stop"); err != nil && !client.IsConflict(err) {
			return interruptFailMsg{err: err}
		}
		return nil
	}
}

// interruptFailMsg reports that the server could not cancel the turn.
type interruptFailMsg struct{ err error }

// applyMode persists a mode change best-effort. Failure is non-fatal because
// the local mode still governs the next turn's request.
func (m *model) applyMode() tea.Cmd {
	agentID := m.opts.AgentID
	mode := m.opts.Mode
	c := m.opts.Client
	return func() tea.Msg {
		if c == nil || agentID == "" {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ag, err := c.GetAgent(ctx, agentID)
		if err != nil {
			return nil
		}
		execCfg := ag.Execution
		execCfg.Mode = mode
		_, _ = c.UpdateAgent(ctx, agentID, client.AgentUpdate{
			Version:   ag.Version,
			Execution: &execCfg,
		})
		return nil
	}
}

// submit starts a task with a prompt this client made or was given.
//
//go:noinline
func (m *model) submit(text string) tea.Cmd { return m.submitWith(text, "", "", nil, nil) }

// submitTyped starts a task with a prompt the person wrote here: view_image
// may open the pictures it names, and it carries those pasted into it and the
// files it mentions.
func (m *model) submitTyped(text string) tea.Cmd {
	m.aside.limits.runs = 0
	text, there := m.filesToSend(text)
	return m.submitWith(text, m.namedFiles(text), strings.Join(m.fileMentions(text), "\n"), m.picturesIn(text), there)
}

func (m *model) submitWith(text, named, mentions string, pictureIDs []int, there *sending) tea.Cmd {
	c := m.opts.Client
	agentID := m.opts.AgentID
	execution := m.opts.turnExecution()
	sessionID, modelFrom := m.sessionID, m.modelFrom
	metadata := taskMetadata(&m.opts)
	if metadata == nil {
		metadata = map[string]string{}
	}
	// Someone is watching: the agent may ask questions (ask_user_question).
	metadata["interactive"] = "true"
	m.keywordMetadata(text, metadata)
	m.planMetadata(metadata)
	if m.pendingTitle == "" {
		m.askTitle(text, metadata)
	}
	if named != "" {
		metadata[core.MetaNamedFiles] = named
	}
	if mentions != "" {
		metadata[core.MetaFileMentions] = mentions
	}
	var pictures [][]byte
	for _, id := range pictureIDs {
		pictures = append(pictures, m.pictures[id])
	}
	m.shellAid.send(metadata)
	metadata, ending := startMetadata(metadata, m.startSource), m.ending
	key := m.submitKey()
	return m.sendToHost(there.freeing(func() tea.Msg {
		if c == nil {
			return turnErrMsg{err: errs.Errorf("no API client configured")}
		}
		wctx, stop := context.WithTimeout(context.Background(), endWait)
		waitEnded(wctx, ending)
		stop()
		input, told := text, []string(nil)
		if there != nil {
			var err error
			if input, told, err = there.with(c, sessionID, agentID, pictureIDs, pictures, text, metadata); err != nil {
				return turnErrMsg{err: err}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		made := ""
		if sessionID == "" && modelFrom != "" {
			var err error
			if made, err = sessionWithModel(ctx, c, agentID, modelFrom); err != nil {
				return turnErrMsg{err: err}
			}
			sessionID = made
		}
		unmake := func() {
			if made != "" {
				_ = c.DeleteSession(context.WithoutCancel(ctx), made)
			}
		}
		undo := func() {}
		if len(pictures) > 0 && there == nil {
			var names string
			var err error
			if names, undo, err = handOver(ctx, c, sessionID, agentID, pictureIDs, pictures); err != nil {
				unmake()
				return turnErrMsg{err: err}
			}
			metadata[core.MetaPastedImages] = names
		}
		ref, err := c.SubmitTask(ctx, agentID, client.TaskSubmit{
			Input:     input,
			Execution: &execution,
			// Continuing the session gives the model its transcript, so it
			// remembers earlier turns.
			SessionID: sessionID,
			// The project's skills and MCP servers (see extensions.go).
			Metadata: metadata,
		}, key)
		if err != nil {
			undo()
			unmake()
			return turnErrMsg{err: err}
		}
		return turnStartedMsg{taskID: ref.TaskID, program: strings.TrimSpace(ref.TakenForProgram() + "\n" + ref.WithoutFlags()), told: told}
	}))
}

// openStream opens the SSE stream for a task.
//
//go:noinline
func (m *model) openStream(taskID string) tea.Cmd {
	c, onHost := m.opts.Client, m.host() != ""
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		s, err := c.StreamEvents(ctx, taskID)
		if err != nil {
			cancel()
			if onHost && client.Unanswered(err) { // the turn runs there
				return streamReconnectFailedMsg{err: err, taskID: taskID}
			}
			return turnErrMsg{err: err}
		}
		return streamOpenedMsg{stream: s, cancel: cancel, taskID: taskID}
	}
}

// readEvent reads exactly one event (or a stream end) from the open stream.
//
//go:noinline
func (m *model) readEvent() tea.Cmd {
	s := m.stream
	taskID := m.taskID
	if s == nil {
		return nil
	}
	return func() tea.Msg {
		ev, err, done := readStream(s)
		if done {
			return streamEndMsg{err: err, taskID: taskID}
		}
		return eventMsg{ev: ev}
	}
}

// readStream reads the next event, preferring buffered events over the error
// channel (both close together at end of stream).
func readStream(s *client.EventStream) (*core.Event, error, bool) {
	events, errs := s.Events, s.Errs
	for events != nil || errs != nil {
		// Consume already queued events before checking the terminal error.
		select {
		case ev, ok := <-events:
			if ok {
				return ev, nil, false
			}
			events = nil
		default:
		}
		if events == nil && errs == nil {
			break
		}
		select {
		case ev, ok := <-events:
			if ok {
				return ev, nil, false
			}
			events = nil
		case err, ok := <-errs:
			if ok && err != nil {
				return nil, err, true
			}
			errs = nil
		}
	}
	return nil, nil, true
}

// fetchResult is the task's answer after a terminal event: the event's own, or
// one that is asked for.
func (m *model) fetchResult(ev *core.Event) tea.Cmd {
	c := m.opts.Client
	taskID := m.taskID
	return func() tea.Msg {
		if ev != nil {
			if out, _ := ev.Data["output"].(string); out != "" {
				return resultMsg{res: &client.TaskResult{Output: out}, final: ev}
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		res, err := c.Result(ctx, taskID)
		if err != nil && ev != nil {
			// A daemon that sent the event before saving the state refuses
			// the result (409, task not finished): no reason to show the turn
			// as failed.
			if out, ok := ev.Data["output"].(string); ok {
				return resultMsg{res: &client.TaskResult{Output: out}, final: ev}
			}
		}
		return resultMsg{res: res, err: err, final: ev}
	}
}

// handleEvent folds one SSE event into the model.
func (m *model) handleEvent(ev *core.Event) (*model, tea.Cmd) {
	var cmds []tea.Cmd
	switch {
	case ev.Type == "model.delta", ev.Type == "model.restart", ev.Type == "model.fallback", ev.Type == "context.compacting", ev.Type == "tool.start", ev.Type == "turn.start", strings.HasPrefix(ev.Type, "task."):
		// The retried request answered, or the turn moved on (PRD-045).
		m.retry = nil
	}
	switch ev.Type {
	case "permission.mode":
		// The agent's plan was approved, or edits were allowed for the
		// session: the footer follows.
		if p, _ := ev.Data["mode"].(string); p != "" {
			m.opts.Permission = core.PermissionMode(p)
			m.permGen++
		}
		return m, m.readEvent()
	case "question.asked":
		m.openQuestions(ev)
	case "question.answered":
		m.closeAnswered(ev)
	case "tool.start":
		m.modelStarted()
		// Text the model wrote before this call goes into the transcript
		// here, above the call, and moves up with the conversation.
		m.flushAnswer()
		name, _ := ev.Data["tool"].(string)
		callID, _ := ev.Data["tool_call_id"].(string)
		if name == "bash" && callID != "" {
			if bg, _ := decodeArgsMap(ev.Data["arguments"])["run_in_background"].(bool); !bg {
				m.fgShell = callID // ctrl+b can move it to the background
			}
		}
		if name == "ask_user_question" || name == "exit_plan_mode" || name == "todo_write" {
			// No tool row: the dialog and its answered block, or the list, stand for it.
			if m.askCalls == nil {
				m.askCalls = map[string]bool{}
			}
			m.askCalls[callID] = true
			break
		}
		m.tools++
		command, _ := ev.Data["command"].(string)
		if name != "" {
			m.toolNames = append(m.toolNames, name)
		}
		if m.actIndex == nil {
			m.actIndex = map[string]int{}
		}
		m.actIndex[callID] = len(m.toolActs)
		act := toolAct{Name: name, Command: command}
		act.Added, act.Removed = changedLines(name, decodeArgsMap(ev.Data["arguments"]))
		m.toolActs = append(m.toolActs, act)
		if t := strings.ToLower(name); (t == "task" || t == "delegate") && callID != "" {
			// The row is drawn from subagent.* events at view time.
			if m.agentRows == nil {
				m.agentRows = map[string]*agentRow{}
			}
			desc := toolPreviewN(name, ev.Data, 200)
			m.agentRows[callID] = &agentRow{CallID: callID, Turn: m.taskID, Description: desc, Started: time.Now()}
			m.history = append(m.history, agentRowMarker(callID))
			break
		}
		// The header is one line, cut with "…" at the window's edge when it
		// is drawn; calls in a row fold into one group row (tool_groups.go).
		m.startToolRow(callID, name, command, toolPreviewN(name, ev.Data, previewCells))
		m.openTool = callID
	case "tool.end":
		m.side.stale = true
		callID, _ := ev.Data["tool_call_id"].(string)
		if m.askCalls[callID] {
			break
		}
		if callID == m.fgShell {
			m.fgShell = ""
		}
		delete(m.liveTails, callID)
		summary, _ := ev.Data["summary"].(string)
		if strings.HasPrefix(summary, "Running in the background") {
			cmds = append(cmds, m.pollShells())
		}
		if more, _ := ev.Data["skills"].(bool); more {
			cmds = append(cmds, m.loadSkills(false))
		}
		isErr, _ := ev.Data["is_error"].(bool)
		failed := isErr || strings.HasPrefix(summary, "Error")
		refusal, _ := ev.Data["refusal"].(map[string]any)
		said := refusalWords(refusal)
		if i, ok := m.actIndex[callID]; ok && !failed {
			cmds = append(cmds, m.prAfter(m.toolActs[i].Command))
		} else if ok {
			no := summary == runtime.StoppedSummary || summary == runtime.DeclinedSummary
			m.toolActs[i].Declined, m.toolActs[i].Failed = no, !no
			if refusal["by"] == "auto_mode" || strings.Contains(summary, "Auto mode blocked this action") {
				m.turnBlocked = true
				m.toast, m.toastUntil = i18n.F("%s blocked by auto mode · /permissions", m.toolActs[i].Name)+blockRule(summary), time.Now().Add(8*time.Second)
			}
			if refusal["by"] == "rule" || isPermBlock(summary) {
				a := m.toolActs[i]
				m.recordPermBlock(a.Name+"("+a.Command+")", cmp.Or(said, summary))
			}
		}
		summary = cmp.Or(said, summary)
		if r := m.agentRows[callID]; r != nil {
			r.Ended, r.Summary = true, summary
			r.rev++
			if strings.HasPrefix(summary, "Backgrounded") {
				r.Background = true
			}
			break
		}
		// The ⎿ block under the call, as the reference: the summary, then
		// file previews or the command's output, stderr in red.
		block := ""
		if summary != "" {
			detail := append(anyStrings(ev.Data["preview"]), anyStrings(ev.Data["output"])...)
			m.findFooterLinks(strings.Join(append([]string{summary}, append(detail, anyStrings(ev.Data["stderr"])...)...), "\n"))
			more, _ := ev.Data["more"].(float64)
			if ev.Data["unsandboxed"] == true {
				summary = outsideNote(true, "") + " · " + summary
			}
			block = cutBlock(&m.opts, callID, RenderToolBlock(&m.opts, summary, detail, anyStrings(ev.Data["stderr"]), int(more), failed), int(more))
		}
		m.endToolRow(callID, block, failed)
		if comment := str(ev.Data["comment"]); comment != "" {
			// Not in the call's block: folded calls would hide it.
			m.history = append(m.history, commentLine(&m.opts, comment))
		}
		if changes := changesBlock(&m.opts, ev.Data["changes"], changedShown, flowWidth); changes != "" {
			m.history = append(m.history, changes)
		}
		if callID == m.openTool {
			m.flushNotices()
		}
	case "subagent.progress":
		m.side.stale = true
		m.applyAgentRowEvent(ev)
	case "subagent.started", "subagent.finished":
		m.applyAgentRowEvent(ev)
		m.applySubagentEvent(ev)
		agentWarnings(m, ev)
		cmds := []tea.Cmd{m.readEvent(), m.ensurePolling(), m.wakeForAgents()}
		if n, _ := ev.Data["blocked"].(float64); n > 0 {
			if m.agentBlocked = true; !m.running {
				cmds = append(cmds, m.loadAutoBlocks(true))
			}
		}
		return m, tea.Batch(cmds...)
	case core.EventHostRefused:
		host, _ := ev.Data["host"].(string)
		m.turnBlocked = true
		m.toast, m.toastUntil = i18n.F("The sandbox refused a connection to %s · /permissions", shownText(host)), time.Now().Add(8*time.Second)
	case core.EventPathClosed:
		path, _ := ev.Data["path"].(string)
		m.turnBlocked = true
		m.toast, m.toastUntil = i18n.F("The sandbox closes %s to commands · /permissions", shownText(path)), time.Now().Add(8*time.Second)
	case "goal.checked":
		m.goalCheckedEvent(ev)
	case "session.notice_delivered":
		// A session this one spawned finished its turn (spawn_session).
		m.showSessionNotice(ev)
	case "user.message":
		// The turn read prompts typed meanwhile, at a tool boundary: they
		// join the conversation here.
		m.applyUserMessage(ev)
	case "settings.switches_off":
		m.applySwitchesOff(ev)
	case "session.worktree":
		m.applyWorktree(ev)
	case "session.titled": // a SessionStart hook named it
		if t, _ := ev.Data["title"].(string); t != "" {
			m.opts.SessionTitle, m.titleAuto, m.pendingTitle = termtext.Printable(t), false, ""
		}
	case "hook.started":
		if name, _ := ev.Data["event"].(string); name == hooks.SessionStart || name == hooks.PreCompact {
			m.hooksOf = name
		}
	case "monitor.started":
		m.monitorStarted(ev)
		cmds = append(cmds, m.pollShells())
	case "channel.started":
		m.channelStarted(ev)
	case "channel.message":
		m.addNotice(noticeRow(&m.opts, core.Notice{Text: str(ev.Data["text"])}) + "\n")
	case "hook.missed":
		m.flushAnswer()
		m.history = append(m.history, m.noticeLine(HookMissed(ev.Data)))
	case "hooks.withheld", "hook.finished", "skill.command":
		m.hooksOf = ""
		m.applyHookEvent(ev)
		cmds = append(cmds, m.hookSequence(ev))
	case "model.delta":
		m.modelStarted()
		if text, ok := ev.Data["text"].(string); ok {
			m.showDelta(ev)
			m.outChars += len(text)
		}
	case "model.restart":
		// The provider sent the call again after its stream broke: drop
		// the text streamed so far; the retry streams it afresh.
		m.answer, m.answerBuf = "", nil
	case "turn.start":
		// A new model call: the previous call's text is a block of its own
		// (it used to run on into this one's: "…matrix.I found…").
		m.flushAnswer()
		m.readUsage(ev)
	case "task.progress", "memory.updated":
		m.readUsage(ev)
	case "todo.updated":
		m.applyTodo(ev)
	case "model.retry", "model.waiting":
		at := time.Now()
		if !ev.At.IsZero() && ev.At.Before(at) {
			at = ev.At // read again, as in a conversation opened later
		}
		m.readRetry(ev, at)
	case "tool.output":
		// The newest lines of the running command (PRD-048).
		if id, _ := ev.Data["tool_call_id"].(string); id != "" {
			tail, _ := ev.Data["tail"].(string)
			if m.liveTails == nil {
				m.liveTails = map[string]string{}
			}
			m.liveTails[id] = tail
		}
	case "prompt.files":
		m.addPromptFiles(ev)
	case "instructions.imports":
		m.imports = importRows(ev.Data)
	case "instructions.cut":
		if text := InstructionsCut(ev.Data); text != m.saidCut {
			m.saidCut = text // once, not with every turn
			m.history = append(m.history, m.styles.yellow.Render("⚠ "+strings.ReplaceAll(text, "\n", "\n  "))+"\n")
		}
	case "context.usage", "context.compacting", "context.compacted", "context.compact_failed":
		m.readContext(ev)
		if line := RenderEvent(&m.opts, ev); line != "" {
			m.history = append(m.history, line)
		}
	case "review.scope":
		m.history = append(m.history, m.reviewNotice(ev.Data))
	case "permission.saved":
		m.history = append(m.history, renderRuleSaved(m.styles, ev))
	case "model.fallback":
		m.history = append(m.history, m.noticeLine(Fallback(ev.Data)))
		if to, _ := ev.Data["to"].(string); ev.Data["restricted"] == true {
			m.opts.Model = to
		}
	case "model.effort_off":
		m.history = append(m.history, m.noticeLine(EffortOff(ev.Data)))
	case "model.effort_limited":
		m.history = append(m.history, m.noticeLine(EffortLimited(ev.Data)))
	case "model.learned":
		m.history = append(m.history, m.noticeLine(Learned(ev.Data)))
	case "skill.model":
		if said, problem := SkillModel(ev.Data); problem {
			m.history = append(m.history, m.noticeLine(said))
		} else {
			m.history = append(m.history, RenderEvent(&m.opts, ev)+"\n")
		}
	case "model.reasoning_off", "snapshot.waiting", "snapshot.failed": // its reason can be many lines of git's
		m.history = append(m.history, RenderEvent(&m.opts, ev))
	case "budget.unpriced", "budget.warning", "storage.failed", "permission.unsaved":
		// All of it: what to do about it stands at the end.
		text := strings.TrimSpace(stripANSI(RenderEvent(&m.opts, ev)))
		m.history = append(m.history, m.styles.yellow.Render(strings.ReplaceAll(text, "\n", "\n  "))+"\n")
	case "task.completed":
		m.flushNotices()
		return m, m.fetchResult(ev)
	case "task.failed":
		m.flushNotices()
		m.addLostTurn(ev)
		msg, _ := ev.Data["error"].(string)
		m.running = false
		m.closeStream()
		m.flushAnswer()
		if strings.TrimSpace(msg) == "" {
			msg = i18n.T("The turn failed and gave no reason. Send your message again; onlybash logs may say more.")
		}
		m.notify.turnEnd = turnFailed
		m.history = append(m.history, m.errorLine(failureWords(ev, msg)))
		wait := m.waitForLimit(ev, time.Now())
		failure, _ := ev.Data["failure"].(string)
		retry, waits := m.retryGoal(failure, false)
		if !waits {
			m.pauseGoalAfterFailure(msg)
		}
		return m, tea.Batch(wait, retry, m.readEvent())
	case "task.cancelled":
		m.pauseGoal()
		m.flushNotices()
		m.addLostTurn(ev)
		m.running = false
		m.notify.turnEnd = turnStopped
		m.closeStream()
		m.flushAnswer()
		m.history = append(m.history, stoppedMark(&m.opts))
		return m, m.readEvent()
	}
	return m, tea.Batch(append(cmds, m.readEvent())...)
}

// readContext updates the footer's ctx% from a context.* event: the share of
// the auto-compaction threshold the conversation now fills.
func (m *model) readContext(ev *core.Event) {
	used, ok := ev.Data["context_tokens"].(float64)
	if !ok {
		used, ok = ev.Data["tokens_after"].(float64)
	}
	limit, _ := ev.Data["autocompact_tokens"].(float64)
	if ok {
		m.ctxUsed = int(used)
	}
	if parts, isMap := ev.Data["breakdown"].(map[string]any); isMap {
		m.ctxParts = map[string]int{}
		for k, v := range parts {
			if n, isNum := v.(float64); isNum {
				m.ctxParts[k] = int(n)
			}
		}
	}
	if limit > 0 {
		m.ctxLimit = int(limit)
	}
	switch ev.Type {
	case "context.compacted":
		m.noteCompacted() // the summary is a new, short prompt
	case "context.usage":
		m.ctxOnDemand, _ = ev.Data["mcp_on_demand"].(bool)
		read, _ := ev.Data["cache_read_tokens"].(float64)
		m.noteCache(int64(read))
		m.noteAnswer(ev)
		m.readLimits()
		m.noteUsage(ev.Data)
		// Prompt-cache accounting per request, summed for /usage (PRD-044).
		in, _ := ev.Data["input_tokens"].(float64)
		write, _ := ev.Data["cache_write_tokens"].(float64)
		m.promptIn += int64(in)
		m.promptCacheRead += int64(read)
		m.promptCacheWrite += int64(write)
	}
	if ok && limit > 0 {
		m.ctxPercent = min(100, int(used*100/limit))
	}
}

// readUsage updates the token and cost counters from an event payload.
//
//go:noinline
func (m *model) readUsage(ev *core.Event) {
	if n, ok := ev.Data["used_tokens"].(float64); ok {
		m.tokens = int64(n)
	}
	if n, ok := ev.Data["tokens"].(float64); ok {
		m.tokens = int64(n)
	}
	if c, ok := ev.Data["used_cost"].(float64); ok {
		m.cost = c
	}
	if c, ok := ev.Data["cost_usd"].(float64); ok {
		m.cost = c
	}
}

// addSessionCost adds a model call made outside a turn (/compact, a goal
// check) to the session's cost; nil is a call without a known price.
func (m *model) addSessionCost(usd *float64) {
	if usd != nil {
		m.sessCost += *usd
	}
}

// finishTurn commits the completed turn to the transcript.
func (m *model) finishTurn(final *core.Event, res *client.TaskResult, err error) {
	m.running = false
	m.clearReconnect()
	m.closeStream()
	if err != nil {
		m.notify.turnEnd = turnFailed
		m.flushAnswer()
		m.history = append(m.history, m.errorLine(err.Error()))
		return
	}
	output := m.answer
	m.notify.reply = ""
	if res != nil && res.Output != "" {
		m.notify.reply = noticeLine(res.Output)
		output = res.Output
	}
	elapsed, ended := time.Since(m.started), time.Now()
	if final != nil {
		m.readUsage(final)
		if !final.At.IsZero() {
			ended = final.At // of a turn that is only shown again, too
		}
		if ms, ok := final.Data["elapsed_ms"].(float64); ok && ms > 0 {
			elapsed = time.Duration(ms) * time.Millisecond
		}
	}
	declined := output == runtime.DeclinedOutput // the line under the call has asked already
	if output == "" {
		output = i18n.T("task completed")
	} else if !declined {
		m.answers = append(m.answers, output) // for /copy
		m.findFooterLinks(output)
	}
	m.sessTurns++
	m.sessCost += m.cost
	m.sessTokens += m.tokens
	m.sessAPI += elapsed
	if m.sessTools == nil {
		m.sessTools = map[string]int{}
	}
	for _, a := range m.toolActs {
		m.sessTools[a.Name]++
	}
	summary := TurnSummary(m.toolActs)
	if m.groupSaysAll() {
		summary = ""
	}
	if done, total := m.todoCounts(); total > 0 {
		if summary != "" {
			summary += " · "
		}
		summary += i18n.F("%d/%d todos", done, total)
	}
	said := ""
	if shown, other := m.shownInstead(); other && strings.TrimSpace(shown) != "" {
		said = RenderAssistant(&m.opts, shown, flowWidth)
	} else if !declined && !other {
		said = RenderAssistant(&m.opts, output, flowWidth)
	}
	m.history = append(m.history,
		RenderStatusSummary(&m.opts, "Thought", elapsed, summary)+said+
			renderTurnEnd(&m.opts, m.opts.clock(ended), CostVerb(m.turn), elapsed, m.tokens, m.cost, m.stillRunning(), m.runningRuns(), m.runningCalls()))
}

func (m *model) closeStream() {
	if m.openTool != "" || len(m.heldNotices) > 0 {
		m.flushNotices() // the turn is over: nothing more to wait for
	}
	if m.stream != nil {
		m.stream.Close()
		m.stream = nil
	}
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
}

// contentWidth is the usable body width.
//
//go:noinline
func (m *model) contentWidth() int {
	if m.width <= 0 {
		return 80
	}
	return m.width
}

// flowCells is what the conversation is laid out for: joinBit and slideBit ask
// for more.
//
//go:noinline
func (m *model) flowCells() int {
	width := m.contentWidth()
	if m.slides() {
		width |= slideBit
	}
	if m.joins {
		width |= joinBit
	}
	return width
}

// defaultPlaceholder is the prompt placeholder on the main conversation. The
// model keeps a placeholder in English and layout shows it in the language.
var defaultPlaceholder = i18n.Mark(`Try "how does <filepath> work?"`)

// View implements tea.Model. The bottom block (menus, prompt box, footer and
// agent panel) is laid out first so the transcript gets exactly the rows
// that remain, keeping the prompt anchored however many agents are listed.
func (m model) View() string {
	if t := m.transcript; t != nil && t.printed {
		return m.renderTranscriptBar(m.contentWidth())
	}
	out, _ := m.layout()
	out = m.linkFooter(m.linkPR(m.linkPaths(m.linkIssues(termtext.NoWrap(termtext.Filter(out))))))
	if m.overlay == nil && m.sideShown() {
		return m.beside(out)
	}
	return out
}

// layout renders the screen and reports the clickable spans in absolute
// screen rows. View has a value receiver, so the mouse handler recomputes
// the layout rather than reading spans cached by a previous render. It
// changes the model: call it on a copy.
func (m *model) layout() (string, []footerSpan) {
	width := m.contentWidth()
	if m.overlay != nil {
		width = m.screenWidth()
		if note := m.questionBehind(); note != "" {
			return fitRows(m.renderAgentHub(width, m.height-2)+"\n"+layoutText(note, width), m.height, nil)
		}
		return fitRows(m.renderAgentHub(width, m.height-1), m.height, nil)
	}
	var bottom textBuilder
	if m.histSearch != nil {
		bottom.WriteString(m.historySearchLine(width))
	}
	if m.mentionOpen {
		if menu := mentionMenu(m.mentionTargets(m.mentionToken()), m.mentionSel, width, m.styles); menu != "" {
			bottom.WriteString(menu)
		}
	}
	bottom.WriteString(m.shellPathMenu(width))
	// The command menu renders above the upper rule, as in the reference.
	if m.argumentsOpen() {
		bottom.WriteString(m.drawArguments(width))
	} else if m.menuOpen {
		if menu := slashMenu(m.menuFilter(), m.menuSel, width, m.styles, m.currentModelName(), m.skillCmds...); menu != "" {
			bottom.WriteString(menu)
		} else {
			bottom.WriteString(m.noCommandMatches(width))
		}
	}
	var spans []footerSpan
	if p, ok := m.openPanel(); ok {
		// It takes the prompt box's place.
		bottom.WriteString(p.view(m, width))
		if m.stray {
			bottom.WriteString("  " + m.styles.yellow.Render(i18n.T("Enter once more to choose · what you typed is no answer")) + "\n")
		}
		if m.clickWaits(nil) {
			bottom.WriteString("  " + m.styles.yellow.Render(i18n.T("Click it once more, or press Enter, to choose")) + "\n")
		}
		if note := m.questionBehind(); note != "" {
			bottom.WriteString(note + "\n")
		}
	} else if m.question != nil && !m.questionWaits() {
		// So do the agent's questions.
		bottom.WriteString(m.renderQuestionSheet(width))
	} else {
		if m.question != nil {
			// The person is writing: the prompt line stays, below it.
			bottom.WriteString(m.renderQuestionSheet(width))
		}
		panel, panelSpans := m.renderAgentPanel(width)
		var inputRows []string
		if m.find != nil && m.find.active {
			// The search prompt takes the composer's place; its draft stays.
			inputRows = []string{m.renderSearchPrompt(width)}
		} else {
			if m.viewKey == "" && len(m.queued) == 0 && m.goal != nil {
				if m.goal.paused && m.input.Placeholder == defaultPlaceholder {
					m.input.Placeholder = i18n.Mark("Send a message to resume")
					if m.goal.quotaExhausted {
						m.input.Placeholder = i18n.Mark("Check provider limits or use /model")
					} else if m.goal.rateLimited {
						m.input.Placeholder = i18n.Mark("Resend your message to try again")
					}
				} else if m.running && m.input.Placeholder == defaultPlaceholder {
					m.input.Placeholder = ""
				}
			}
			input := &m.input // the model is View's own copy
			input.Placeholder = i18n.Look(input.Placeholder)
			input.PlaceholderStyle = m.styles.dim.lipgloss() // textinput's own is too dark
			if text := m.shownSuggestion(); text != "" {
				if input.Placeholder = text; input.Width > 0 {
					input.Placeholder = fitWidth(text, input.Width)
				}
			}
			if m.panelFocus || m.bgFocus {
				// ↓ moved the focus to the agent (or shell) list below: the
				// input bar shows no cursor until ↑ or esc brings it back.
				input.Blur()
			}
			// Every line wraps onto as many rows as it needs; textinput's own
			// View scrolls horizontally instead. The usable width per row is
			// textinput's Width (the prompt glyph sits outside it), so the fit
			// test matches exactly what textinput would show. A value that fits
			// keeps textinput's view (it pads the row and draws the cursor); an
			// overflowing one is folded here, keeping the cursor row visible when
			// the terminal is too short for all the rows.
			hint := m.commandArgumentHint()
			appendHint := func(rows []string) []string {
				if hint == "" || len(rows) == 0 {
					return rows
				}
				// The argument hint (a skill's argument-hint or a builtin's
				// syntax) follows the prompt dim: ❯ /goal  [<condition> | clear].
				last := len(rows) - 1
				sep := ""
				if m.plain {
					sep = " " // wrapInput leaves out the cursor cell plain mode does not draw
				}
				room := width - lipgloss.Width(rows[last]) - lipgloss.Width(sep)
				if room > 1 {
					rows[last] += sep + m.styles.dim.Render(fitWidth(hint, room))
				}
				return rows
			}
			prompt := input.Prompt
			if !m.plain {
				prompt = input.PromptStyle.Render(prompt)
			}
			several, cursorRow := len(m.pasteHead)+len(m.pasteTail) > 0, 0
			if several {
				input.Placeholder = ""
			}
			edited := prompt
			if len(m.pasteHead) > 0 {
				edited, input.Prompt = "", "" // the glyph is on the first line
			}
			if !m.vimSelecting() && (input.Value() == "" || inputFitsOnOneRow(input.Value(), input.Width) && hint == "") {
				inputRows = []string{m.withCaret(input)}
			} else {
				inputRows, cursorRow = wrapInput(input.Value(), input.Position(), edited, input.Width, input.Focused(), m.noCaret(), m.styles)
				if m.vimSelecting() {
					inputRows, cursorRow = m.vimWrap(edited, input.Width)
				}
				inputRows = appendHint(inputRows)
			}
			inputRows = m.promptHits(inputRows, len(m.pasteHead), input.Value())
			if several || len(inputRows) > 1 {
				// Cap the rows to what the terminal height leaves after the
				// fixed chrome: two rules, the footer (and the status line),
				// menus and notes above the prompt, the live spinner/tip, the
				// agent panel, and at least one transcript line.
				overhead := 2 + 1 + 1 + rowsOf(bottom.String(), width) // rules + footer + body + menus
				overhead += len(m.statusRows())
				if panel != "" {
					overhead += strings.Count(panel, "\n")
				}
				live := ""
				if m.viewKey == "" && m.animationVisible() {
					live = m.liveView()
				} else if s := m.agentLiveStatus(); s != "" {
					live = s
				}
				if m.viewKey == "" {
					live += m.todoBlock()
				}
				if live != "" {
					overhead += rowsOf(live, width)
				}
				overhead += rowsOf(m.stoppedLines(width)+m.limitLines(width)+m.notesLine(width), width)
				limit := max(1, m.height-overhead)
				if m.height <= 0 {
					limit = 1000 // the size is not known yet
				}
				inputRows = m.promptRows(inputRows, cursorRow, prompt, limit)
			}
		}
		viewed := m.viewedEntry()
		fs := footerState{
			ShellMode:  m.shellMode,
			Mode:       m.opts.Mode,
			Perm:       m.opts.Permission,
			Cost:       m.cost,
			CtxPercent: m.ctxPercent,
			Agents:     m.agents,
			Remote:     m.remoteAgents,
			RemoteHost: m.remoteHost,
			Running:    m.running,
			Manage:     panel != "" && !m.panelFocus,
			EscToStop:  viewed != nil && viewed.live() && viewed.TaskID != "",
			FlowPauses: m.flow.active() && m.flow.run.State == core.WorkflowRunning && m.flowPhaseTask(),
			Shells:     len(m.backgroundShells()),
			Workflows:  m.runningRuns(),
			LargeRun:   m.largeRun(),
			Calls:      m.runningCalls(),
			Monitors:   len(m.backgroundShells()) - m.stillRunning(),
			Ultracode:  m.opts.ultracodeOn(),
			BgFocus:    m.bgFocus,
			Status:     append(m.statusRows(), m.footerLinkRow(width)...),
			StatusPad:  max(0, min(m.opts.StatusLine.Padding, width/2)), // any number may be in the settings
			Vim:        m.vimIndicator(),
			Next:       m.nextReminder(),
		}
		fs.PR, fs.PRState = m.prBadge()
		bottom.WriteString(m.stoppedLines(width) + m.limitLines(width) + m.notesLine(width))
		if m.panelFocus {
			fs.Hint = m.panelHint()
		}
		if fs.Hint == "" && m.mayExpandPaste() {
			fs.Hint = m.styles.dim.Render(i18n.T("paste again to expand"))
		}
		if fs.Hint == "" && m.keywordOn() {
			fs.Hint = m.styles.accent.Render(ultracode) + m.styles.dim.Render(i18n.T(" asks for a workflow · alt+w to skip"))
		}
		if m.shellMode {
			fs.Hint = m.styles.accent.Render(i18n.T("! for shell mode"))
		}
		if !m.exitArmed.IsZero() {
			if m.detachArmed {
				fs.Hint = m.styles.yellow.Render(i18n.T("ctrl+c again to detach (the session keeps running) · esc to interrupt"))
			} else {
				fs.Hint = m.styles.yellow.Render(m.exitHint())
			}
		}
		title := m.opts.SessionTitle
		if m.titleAuto && !m.opts.Attached { // as in Claude Code: names that you gave
			title = ""
		}
		if viewed != nil {
			title = viewed.Brief
		}
		if e := m.openedSession(); e != nil && e.Title != "" {
			title = e.Title
		}
		title = termtext.Printable(title)
		if m.showHelp {
			fs.Shortcuts = shortened(m.shortcutGuide(width), m.height-8, m.styles)
		}
		frame := renderInputFrame(&m.opts, inputRows, width, fs, title)
		frameStart := strings.Count(bottom.String(), "\n")
		bottom.WriteString(frame)
		statusLine := frameStart + strings.Count(frame, "\n") - 1
		if col, end := footerAgentsSpan(fs, width); col >= 0 && !m.showHelp {
			spans = append(spans, footerSpan{Line: statusLine - len(fs.Status), Col: col, End: end, Index: -1})
		}
		spans = append(spans, shiftSpans(panelSpans, statusLine+1)...)
		bottom.WriteString(panel)
	}
	if m.viewKey == "" && m.animationVisible() {
		status := m.liveView()
		status += m.todoBlock()
		spans = shiftSpans(spans, strings.Count(status, "\n"))
		return m.layoutBottom(status+bottom.String(), spans)
	}
	if status := m.agentLiveStatus(); status != "" {
		// The viewed agent's spinner, drawn by the same liveView.
		spans = shiftSpans(spans, strings.Count(status, "\n"))
		return m.layoutBottom(status+bottom.String(), spans)
	}
	block := m.todoBlock()
	return m.layoutBottom(block+bottom.String(), shiftSpans(spans, strings.Count(block, "\n")))
}

// conversationBody draws the conversation pane from the model's history and
// running turn. It is the one renderer of a conversation: the main view uses
// it on the main model, and the agent view on a replay model fed the agent's
// recorded events through handleEvent (agents_replay.go), so anything changed
// here or in the event handling shows in both.
func (m *model) conversationBody() string {
	// The header is drawn at view time so it fits the window and shows
	// the current model after /model. Static blocks come from the render
	// cache (PRD-001); marker blocks are expanded per render.
	body, _ := m.cachedHistoryBody()
	return m.appendTail(body)
}

// addPrompt adds a prompt the operator sent to the conversation, as the
// start of a turn (shared with the agent view's replay).
func (m *model) addPrompt(text string) {
	if s := renderShellTurn(&m.opts, text, flowWidth); s != "" {
		m.history = append(m.history, s)
		return
	}
	m.history = append(m.history, RenderUserTurn(&m.opts, wrapPrompt(text, flowWidth)))
}

// notesLine is what stands above the prompt, flush right: Claude Code's
// passing notice, then the goal. "" for nothing; layoutBottom wraps it in a
// narrow window.
func (m *model) notesLine(width int) string {
	var notes []string
	if m.stashedDraft != nil {
		notes = append(notes, m.styles.dim.Render(i18n.T("draft stashed")))
	}
	if n := m.notice(); n != "" {
		notes = append(notes, m.styles.dim.Render(flatRow(n)))
	}
	if g := m.goalIndicator(); g != "" {
		notes = append(notes, m.styles.goal.Render(g))
	}
	if m.others > 0 {
		room := width
		if len(notes) > 0 {
			room -= lipgloss.Width(strings.Join(notes, " · ")) + 3
		}
		if room < 20 {
			room = width // a row of its own
		}
		notes = append([]string{m.styles.dim.Render(m.othersNotice(room))}, notes...)
	}
	if len(notes) == 0 {
		return ""
	}
	t := strings.Join(notes, m.styles.dim.Render(" · "))
	return strings.Repeat(" ", max(0, width-lipgloss.Width(t)-1)) + t + "\n"
}

// rowsOf is how many rows text takes in the window.
func rowsOf(text string, width int) int { return strings.Count(layoutText(text, width), "\n") }

func (m *model) layoutBottom(bottomText string, spans []footerSpan) (string, []footerSpan) {
	if m.styles != nil && m.styles.clean != nil {
		m.styles = m.styles.clean // the marks are for the rows below
	}
	bottomText, spans = m.wrapBottom(bottomText, spans)
	bottomLines := strings.Count(bottomText, "\n")
	avail := m.height - bottomLines - 1
	if m.height > 0 && avail < 1 { // no room for the conversation
		if m.metrics != nil {
			m.metrics.avail = 0
		}
		return fitRows(bottomText, m.height, spans)
	}
	if m.metrics != nil {
		m.metrics.avail = avail
	}
	body := m.bodyView(avail, "")
	// Spans are relative to the bottom block; make them absolute.
	bodyLines := strings.Count(body, "\n") + 1
	return body + "\n" + bottomText, shiftSpans(spans, bodyLines)
}

// bodyView renders the transcript area: the main conversation, or the viewed
// agent's. It trims the top so the newest lines stay visible, honouring the
// scroll offset, and pads below so the prompt stays anchored to the bottom.
func (m *model) bodyView(avail int, _ string) string {
	lines := m.displayLines()
	if avail < 1 {
		avail = 1
	}
	start, end := viewRange(len(lines), avail, m.scroll)
	shown := lines[start:end]
	shown = m.slideLines(shown, m.highlightSelection(m.highlightSearch(shown, start), start))
	visible := strings.Join(m.scrolledRows(lines, shown, start), "\n")
	if n := len(shown); n < avail {
		visible += strings.Repeat("\n", avail-n)
	}
	return visible
}

// liveView renders the working state: the animated glyph + verb, a rotating
// tip line above the composer.
func (m *model) liveView() string {
	st := m.styles
	var b textBuilder
	glyph := m.spinnerGlyph()
	// The reference draws the spinner at column 0 with the tip hung under a
	// ⎿ connector: "✽ Pondering…" / "  ⎿  Tip: …".
	status := m.verb + "…" + m.workingStatus(time.Since(m.started))
	if verb := i18n.T("Compacting conversation"); m.compacting && !m.running && m.verb != verb { // a turn that ran meanwhile had words of its own
		m.started, m.verb, m.outChars = m.commandStart, verb, 0
		status = m.verb + "…" + m.workingStatus(time.Since(m.started))
	}
	tip := i18n.Look(m.tip)
	own := tip
	if line := m.retryLine(time.Now()); line != "" {
		tip = line
	} else if m.hooksOf != "" {
		tip = i18n.F("Running the %s hooks…", m.hooksOf)
	}
	if tip == own && (m.compacting || turnedOff(m.opts.screen().SpinnerTipsEnabled)) {
		tip = ""
	}
	if m.plain {
		b.WriteString("\n" + glyph + " " + status + "\n")
		if tip != "" {
			b.WriteString("  ⎿  " + tip + "\n" + m.waitHint(style{}))
		}
	} else {
		b.WriteString("\n" + st.accent.Render(glyph) + st.dim.Render(" "+status) + "\n")
		if tip == "" {
			return b.String()
		} else if tip != own {
			b.WriteString(st.yellow.Render("  ⎿  "+tip) + "\n" + m.waitHint(st.dim))
		} else {
			b.WriteString(st.dim.Render("  ⎿  "+tip) + "\n")
		}
	}

	return b.String()
}

// Run starts the interactive client. It returns when the user exits or the
// context ends. When output is not a TTY it falls back to
// the plain line renderer and reads one task from stdin.
func Run(ctx context.Context, opts Options) error {
	if opts.Out == nil {
		opts.Out = io.Discard
	}
	if opts.Mode == "" {
		opts.Mode = core.ModeAutonomous
	}

	if opts.AgentHub {
		if !isTTY(opts.Out) {
			return errs.Errorf("onlybash agents needs a terminal; use --json for scripting")
		}
	} else if opts.PrintResult || opts.Plain || !isTTY(opts.Out) {
		return runPlain(ctx, &opts)
	}

	// Alternate screen (below): the TUI owns the viewport and restores the
	// operator's scrollback on exit, as the reference does.
	var programOpts []tea.ProgramOption
	opts.Plain = opts.Plain || opts.ScreenReader != ""
	if os.Getenv("TERM") == "dumb" { // whatever COLORTERM says
		lipgloss.SetColorProfile(termenv.Ascii)
	}
	if themeName() == "auto" { // asked before the program had the terminal
		dark := termenv.HasDarkBackground()
		lipgloss.SetHasDarkBackground(dark)
		lightTerminal.Store(!dark)
		SetTheme("auto")
	}
	// Keep escape sequences (mouse reports) whole across reads: a split
	// sequence would otherwise leak its tail into the composer as text.
	statusKnown := make(chan bool, 1)
	var keysIn *escapeReader
	if in, cleanup, ok := inputEscapeOptions(os.Stdin); ok {
		if r, ok := in.(*escapeReader); ok {
			r.background, r.status, keysIn = make(chan bool, 1), statusKnown, r
			programOpts = append(programOpts, tea.WithFilter(r.typed))
		}
		defer cleanup()
		programOpts = append(programOpts, tea.WithInput(in))
		if file, tty := termtext.File(opts.Out); tty && opts.ScreenReader == "" {
			on, off := moreKeys(os.Getenv)
			programOpts = append(programOpts, tea.WithOutput(&keyboardFile{File: file, on: on, off: off}))
		}
	}
	useLanguage(&opts)
	m := new(model)
	m.setUp(&opts)
	m.sayEffortAtStart()
	m.keysIn = keysIn
	if m.tab = newTabTitle(); m.tab != nil {
		m.tab.known = statusKnown
		_, _ = io.WriteString(opts.Out, keepTitle)
	}
	m.progressBar = progressTerminal(os.Getenv) && !turnedOff(opts.screen().TerminalProgressBarEnabled)
	if !envvar.Truthy(envvar.DisableMouseClicks) || m.notify.channel != "" || movingTheme() || opts.Recap || questionLimit(&opts) > 0 {
		programOpts = append(programOpts, tea.WithReportFocus())
	}
	run, signalled, hungUp, stop := watchSignals(ctx)
	defer stop()
	// Not Bubble Tea's own signal handler: it waits for ever to say that a
	// SIGTERM came when the context, which the same signal or a hangup ends,
	// has stopped the program first.
	programOpts = append(programOpts, tea.WithContext(run), tea.WithoutSignalHandler())
	var fm *model
	var err error
	if file, tty := termtext.File(opts.Out); opts.ScreenReader != "" && tty {
		fm, err = runScreenReader(run, m, file, programOpts)
	} else {
		var final tea.Model
		final, err = tea.NewProgram(asProgram(m), append(append(programOpts, mouseOptions(keysIn)...), tea.WithAltScreen())...).Run()
		fm = fromProgram(final)
		if fm != nil && fm.progressOn {
			_, _ = io.WriteString(opts.Out, progressOff)
		}
	}
	if m.tab != nil {
		if m.tab.protocol { // the model's copies share it
			_, _ = io.WriteString(opts.Out, statusClear)
		}
		_, _ = io.WriteString(opts.Out, backTitle)
	}
	if fm != nil {
		fm.saveTyped()
	}
	ended := signalled.Load() || ctx.Err() != nil // the latter also by SIGINT
	if ended {
		ctx = client.WithoutRecovery(ctx)
	}
	i18n.Use("en") // the screen is gone; the lines under it are the command's
	if fm != nil && (err == nil || ended && !hungUp.Load()) {
		pauseGoalsOnExit(ctx, fm)
	}
	if fm != nil {
		keepShellOnExit(ctx, fm, hungUp.Load())
		leavePostedOnExit(ctx, fm, hungUp.Load())
		endOnExit(ctx, fm, signalled.Load() || err != nil, hungUp.Load())
	}
	if fm != nil && err == nil && fm.backgrounded != nil {
		return fm.backgrounded
	}
	if fm != nil && err == nil && fm.moved != nil {
		if fm.notes != nil {
			fm.notes.Close() // else the next client reads that another terminal shows this too
		}
		if fm.moved.Open {
			fm.keepUnsent(fm.moved.Visits)
		} else {
			fm.moved.from = fm
		}
		return fm.moved
	}
	if hungUp.Load() {
		return nil // nobody is left to tell
	}
	if fm != nil && err == nil && !ended && opts.Quit != nil && !fm.opts.Attached {
		opts.Quit(Quit{SessionID: fm.sessionID, Turned: fm.used || fm.startSource == "resume" || fm.startSource == "fork", GoesOn: fm.goesOn(),
			Named: fm.opts.SessionTitle != "" && !fm.titleAuto, Worktree: fm.opts.InWorktree})
	}
	return err
}

// runPlain prints the header and, when input is piped, submits a single task
// and streams its result as plain text.
func runPlain(ctx context.Context, opts *Options) error {
	if opts.PrintResult && opts.InputFormat == "stream-json" {
		in := stdinReader
		if in == nil {
			in = os.Stdin
		}
		return runStreamInput(ctx, opts, in)
	}
	out := termtext.Terminal(opts.Out)
	width := 80
	if w := termtext.Width(out); w > 0 {
		width = min(width, w)
	}
	text := opts.InitialPrompt
	if !opts.PrintResult {
		fmt.Fprint(out, RenderHeader(opts, 0), renderTranscriptEntries(opts, newStyles(true), opts.History, width))
		if opts.Warning != "" {
			fmt.Fprintln(out, termtext.Fold(out, "⚠ "+opts.Warning))
		}
		if text == "" {
			var err error
			text, err = readAllStrings()
			if err != nil {
				return err
			}
		}
		text = strings.TrimSpace(text)
		if text == "" {
			fmt.Fprintln(out, "(this is no terminal, so nothing can be typed here; give the task on stdin or as an argument: onlybash -p TASK)")
			return nil
		}
		fmt.Fprint(out, RenderUserTurn(opts, text))
	}

	if opts.Client == nil {
		return errs.Errorf("no API client configured")
	}
	if opts.PrintResult {
		if said, ours, err := printCommand(ctx, opts, &text); ours {
			return printSaid(ctx, opts, said, err)
		}
	}
	ctx, done := opts.untilUnread(ctx)
	defer done()
	if opts.PrintResult && strings.HasSuffix(opts.OutputFormat, "json") {
		watchOutput(ctx, opts)
	}
	execution := opts.turnExecution()
	md := taskMetadata(opts)
	if words := ArgumentMentions(opts.PromptArgument, opts.Workspace, opts.AddDirs, opts.PrintResult); words != "" {
		md[core.MetaFileMentions] = words
	}
	ref, err := submitPrinted(ctx, opts, client.TaskSubmit{
		Input:     text,
		SessionID: opts.SessionID,
		Execution: &execution,
		Metadata:  startMetadata(md, opts.SessionStart),
	})
	if err != nil {
		return notSent(ctx, opts, "error_during_execution", err)
	}
	defer endPrinted(ctx, opts, opts.SessionID, ref.TaskID)
	stream, stop := followStream(ctx, opts.Client, ref.TaskID)
	defer stop()
	if opts.PrintResult && (opts.OutputFormat == "json" || opts.OutputFormat == "stream-json") {
		return printJSON(ctx, opts, ref.TaskID, stream)
	}

	sessionID := opts.SessionID
	if opts.PrintResult {
		defer func() { ReportShells(ctx, opts, sessionID) }()
	}
	start := time.Now()
	var tools int
	var names []string
	var withheld withheldNote
	var waiting waitingNote
	var given givenAnswer
	var live *LiveOutput
	if opts.PrintResult && opts.Verbose {
		live = NewLiveOutput(opts.Err)
	}
	for {
		ev, serr, done := readStream(stream)
		if done {
			if text := given.left(ctx); text != "" && opts.PrintResult {
				fmt.Fprintln(out, text)
			}
			if serr != nil {
				return serr
			}
			if opts.PrintResult {
				return errs.Errorf("the connection to the daemon ended before the turn did. The turn may still run: onlybash agents shows it")
			}
			return nil
		}
		withheld.see(opts, ev)
		waiting.see(opts, ev)
		sayGoal(opts, ev)
		given.see(ev)
		live.See(ev)
		if sessionID == "" {
			sessionID = ev.SessionID
		}
		switch ev.Type {
		case "instructions.imports":
			fmt.Fprint(termtext.Terminal(os.Stderr), ImportsLeftOut(ev.Data))
		case "prompt.files":
			if opts.PrintResult {
				sayFilesLeftOut(ev.Data)
			} else {
				fmt.Fprint(out, promptFiles(opts, anyStrings(ev.Data["files"]), width))
			}
		case "instructions.cut":
			fmt.Fprintln(termtext.Terminal(os.Stderr), "⚠ "+InstructionsCut(ev.Data))
		case "tool.start":
			if opts.PrintResult {
				continue
			}
			tools++
			if name, _ := ev.Data["tool"].(string); name != "" {
				names = append(names, name)
			}
			if line := RenderEvent(opts, ev); line != "" {
				fmt.Fprint(out, line)
			}
		case "model.retry":
			printLimit(os.Stderr, ev)
		case "budget.unpriced", "budget.warning", "storage.failed", "permission.unsaved", "model.effort_off", "model.effort_limited", "model.learned", "model.fallback":
			fmt.Fprint(termtext.Terminal(os.Stderr), RenderEvent(opts, ev))
		case "skill.model":
			if said, problem := SkillModel(ev.Data); problem {
				fmt.Fprintln(termtext.Terminal(os.Stderr), "⚠ "+said)
			}
		case "review.scope":
			if cut := ReviewCut(ev.Data); cut != "" {
				fmt.Fprintln(termtext.Terminal(os.Stderr), "⚠ "+cut)
			}
		case "task.completed":
			if opts.PrintResult {
				res, err := opts.Client.Result(ctx, ref.TaskID)
				if err != nil {
					return err
				}
				_, err = fmt.Fprintln(out, given.shown(res.Output)) // unbroken: it is there to be copied
				return err
			}
			var tokens int64
			var cost float64
			if n, ok := ev.Data["tokens"].(float64); ok {
				tokens = int64(n)
			}
			if c, ok := ev.Data["cost_usd"].(float64); ok {
				cost = c
			}
			elapsed := time.Since(start)
			if ms, ok := ev.Data["elapsed_ms"].(float64); ok && ms > 0 {
				elapsed = time.Duration(ms) * time.Millisecond
			}
			output := ""
			if res, rerr := opts.Client.Result(ctx, ref.TaskID); rerr == nil {
				output = res.Output
			}
			if output == "" {
				output = i18n.T("task completed")
			}
			fmt.Fprint(out,
				RenderStatusSummary(opts, "Thought", elapsed, ToolSummary(tools, names))+
					RenderAssistant(opts, given.shown(output), width)+
					RenderCost(opts, CostVerb(0), elapsed, tokens, cost))
			return nil
		case "task.failed":
			if part, _ := ev.Data["partial_output"].(string); part != "" {
				fmt.Fprintln(out, strings.TrimRight(given.shown(part), "\n"))
			}
			msg, _ := ev.Data["error"].(string)
			return errs.Errorf("%s", msg)
		case "task.cancelled":
			if opts.PrintResult {
				return errs.Errorf("task cancelled")
			}
			return nil
		}
	}
}

// stdinReader is overridden in tests to supply piped input.
var stdinReader io.Reader

func readAllStrings() (string, error) {
	r := stdinReader
	if r == nil {
		r = os.Stdin
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func nextMode(m core.AutonomyMode) core.AutonomyMode {
	for i, x := range modeOrder {
		if x == m {
			return modeOrder[(i+1)%len(modeOrder)]
		}
	}
	return core.ModeAutonomous
}

// errorLine records a failure for the transcript. As in Claude Code, a long
// message is drawn wrapped to the screen, cut to errorFoldLines lines, and
// ends in an ellipsis and "  "+i18n.T("(ctrl+o to expand)"); the transcript view shows it whole.
// The message is kept in errTexts so that each can draw it at the window's
// current width.
func (m *model) errorLine(text string) string {
	m.errNext++
	m.errTexts[m.errNext] = strings.TrimSpace(text)
	if m.errTimes == nil {
		m.errTimes = map[int]time.Time{}
	}
	m.errTimes[m.errNext] = time.Now()
	return errMarker(m.errNext)
}

// noticeLine is errorLine for a warning: it is wrapped at the window's
// current width too, because its end says what to do.
func (m *model) noticeLine(text string) string {
	m.errNext++
	if m.errTimes == nil {
		m.errTimes = map[int]time.Time{}
	}
	m.errTimes[m.errNext] = time.Now()
	m.errTexts[m.errNext] = noticeMark + strings.TrimSpace(text)
	return errMarker(m.errNext)
}

// noticeMark starts the text of a notice among the error texts.
const noticeMark = "⚠ "

// errMarker stands in the transcript for an error row drawn at view time.
func errMarker(id int) string { return "\x00err:" + strconv.Itoa(id) + "\x00" }

// resetErrors drops the recorded errors and their expansion state, when the
// transcript they appeared in is cleared.
func (m *model) resetErrors() {
	m.errTexts = map[int]string{}
	m.expandedErrs = map[int]bool{}
	m.errNext = 0
}

var errMarkerRE = lazyregexp.New("\x00err:([0-9]+)\x00")

// errorFoldLines is the most rows a long error takes before ctrl+o expands
// it, as in Claude Code's transcript (ten wrapped rows).
const errorFoldLines = 10

// renderError draws one error from its message: wrapped with a hanging
// indent, the shortest messages whole, longer ones folded to errorFoldLines
// rows with a "…" and the expand hint until expanded.
func (m *model) renderError(id int, text string) string {
	mark, style := "✗ ", m.styles.red
	if strings.HasPrefix(text, noticeMark) {
		mark, style = noticeMark, m.styles.yellow
	}
	lines := m.foldedErrorLines(text)
	expanded := m.expandedErrs[id] || m.opts.ScreenReader != ""
	shown := lines
	if !expanded && len(lines) > errorFoldLines {
		shown = append(append([]string{}, lines[:errorFoldLines]...), "…")
	}
	var b textBuilder
	b.WriteString(style.Render(mark))
	for i, l := range shown {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(style.Render(l))
	}
	if len(lines) > errorFoldLines && !expanded {
		b.WriteString("\n" + m.styles.dim.Render("  "+i18n.T("(ctrl+o to expand)")))
	}
	return b.String() + "\n\n"
}

// warningMarker stands in the transcript for the start's warning, which is
// wrapped at view time: its end says what to do.
const warningMarker = "\x00warning\x00"

// expandErrors draws the start's warning and every error marker in body and, for ctrl+o, reports
// whether any error was long enough to expand.
func (m *model) expandErrors(body string) (string, bool) {
	if strings.Contains(body, warningMarker) {
		parts := strings.Split("⚠ "+m.opts.Warning, "\n\n")
		for i, p := range parts {
			parts[i] = m.styles.yellow.Render(wrapPrompt(p, max(20, m.contentWidth())))
		}
		body = strings.ReplaceAll(body, warningMarker, strings.Join(parts, "\n\n")+"\n\n")
	}
	if !strings.Contains(body, "\x00err:") {
		return body, false
	}
	expandable := false
	out := errMarkerRE.ReplaceAllStringFunc(body, func(s string) string {
		id, _ := strconv.Atoi(errMarkerRE.FindStringSubmatch(s)[1])
		if !m.expandedErrs[id] && len(m.foldedErrorLines(m.errTexts[id])) > errorFoldLines {
			expandable = true
		}
		return m.renderError(id, m.errTexts[id])
	})
	return out, expandable
}

// foldedErrorLines is an error's wrapped rows at the window's width.
func (m *model) foldedErrorLines(text string) []string {
	text = strings.TrimPrefix(text, noticeMark)
	rows := layoutText("✗ "+wrapPrompt(text, flowWidth), m.flowCells())
	return strings.Split(strings.TrimPrefix(rows, "✗ "), "\n")
}

// exitWindow is how long a first ctrl+c stays armed.
const exitWindow = 2 * time.Second

// exitDisarmMsg clears an armed exit that was not confirmed in time.
type exitDisarmMsg struct{ at time.Time }

// headerMarker stands in the transcript for the header block, which is
// rendered at view time.
const headerMarker = "\x00onlybash-header\x00"

// cyclePermission advances shift+tab's permission cycle and tells the
// server, so a running turn or workflow phase follows at its next tool call.
func (m *model) cyclePermission() tea.Cmd {
	return m.choosePermission(nextPerm(m.opts.Permission, m.opts.AllowBypass, m.opts.NoAuto))
}

// addNotice appends a transcript notice (an agent finished, …), or holds
// it while a tool row still waits for its result.
func (m *model) addNotice(s string) {
	if m.openTool != "" && m.running {
		m.heldNotices = append(m.heldNotices, s)
		return
	}
	m.history = append(m.history, s)
}

// flushNotices writes the held notices once the open tool row is complete.
func (m *model) flushNotices() {
	m.openTool = ""
	m.history = append(m.history, m.heldNotices...)
	m.heldNotices = nil
}

//go:noinline
func (o *Options) turnExecution() core.ExecutionConfig {
	e := o.Execution
	e.Mode = o.Mode
	e.PermissionMode = o.Permission
	if o.MaxCost > 0 && (e.MaxBudgetUSD == 0 || o.MaxCost < e.MaxBudgetUSD) {
		e.MaxBudgetUSD = o.MaxCost
	}
	if o.MaxTurns > 0 && (e.MaxTurns == 0 || o.MaxTurns < e.MaxTurns) {
		e.MaxTurns = o.MaxTurns
	}
	return e
}

// workingStatus is the parenthetical after the verb. As in Claude Code it
// appears once the model has produced tokens ("(7s · ↓ 129 tokens)"), or
// after workingQuiet with none, so a silent wait still shows its length.
func (m *model) workingStatus(elapsed time.Duration) string {
	out := int64((m.outChars + 3) / 4) // estimated output tokens
	if out <= 0 {
		if elapsed < workingQuiet {
			return ""
		}
		return " (" + shortDuration(elapsed) + ")"
	}
	return i18n.F(" (%s · ↓ %s tokens)", shortDuration(elapsed), humanTokens(out))
}

// workingQuiet is how long the working line goes without a timer while no
// output has arrived. Claude Code shows its timer with the first streamed
// tokens (7–10s in evidence/121); OnlyBash receives output per model call,
// so the timer also appears after this long.
const workingQuiet = 10 * time.Second

// scrollLines is how far one mouse-wheel notch scrolls.
const scrollLines = 3

// scrollBy scrolls the transcript n lines up (n < 0: down), between the
// bottom (0) and the top of the conversation.
//
//go:noinline
func (m *model) scrollBy(n int) {
	m.scroll = max(0, min(m.scroll+n, m.maxScroll()))
}

// bodyLines counts the transcript's lines as drawn.
//
//go:noinline
func (m *model) bodyLines() int { return len(m.displayLines()) }

// maxScroll is the offset that shows the transcript's first line at the top.
func (m *model) maxScroll() int {
	return max(0, m.bodyLines()-m.viewportHeight())
}

// flushAnswer moves the text streamed so far into the transcript as its own
// block, so tool calls and later text follow it in order.
func (m *model) flushAnswer() {
	if strings.TrimSpace(m.answer) != "" {
		m.history = append(m.history, RenderAssistant(&m.opts, m.answer, flowWidth))
		m.findFooterLinks(m.answer)
	}
	m.answer, m.answerBuf = "", nil
}

func plural1(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
