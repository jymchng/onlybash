// Package api implements the OnlyBash Agent API: the external management and
// communication layer. It defines the contract between the outside world and an
// agent, never the agent's internal workflow.
package api

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/fabric"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/store"
)

// Deps are the collaborators the API needs. Everything is injected.
type Deps struct {
	_       [0]func()
	Config  *config.Config
	Store   store.Store
	Fabric  fabric.Fabric
	Runtime runtime.Engine
	// Version is reported by /v1/runtime/info and /healthz.
	Version string
	// Provider describes the configured model provider for diagnostics.
	Provider string
	// Unsaved holds the transcripts that could not be written. Optional.
	Unsaved *runtime.Unsaved
	// Crashes keeps the stack of a panic in a request. Optional.
	Crashes *crash.Log
}

// Server is an http.Handler exposing the Agent API.
type Server struct {
	deps  Deps
	mux   http.Handler
	began time.Time // see countedBefore
	// Exec runs a submitted task; injected by wiring so the API does not
	// depend on runtime internals.
	Exec     TaskExecutor
	received received       // received.go
	starts   sync.WaitGroup // the submitted tasks that Exec starts now
	backlog  backlog
	// shellOutput has the outputs that clients leave behind written one by one.
	shellOutput sync.Mutex
	// CancelTask stops an in-flight task. Optional.
	CancelTask func(taskID string)
	// TaskActive reports whether a task (a subagent's too) still runs in
	// this process. Optional.
	TaskActive func(taskID string) bool

	// FlushSpending writes what was spent and is not yet in the store.
	FlushSpending func()
	// ProjectKey names the project of a folder as spending is kept by it.
	ProjectKey func(dir string) string
	// Subtask serves POST /v1/sessions/{id}/subtasks; program says that no
	// person sent it. Optional.
	Subtask func(ctx context.Context, sessionID, task, description string, program bool) (*Subtask, error)
	// ActiveTasks counts the turns that run in this process. Optional.
	ActiveTasks      func() int
	load             load                  // load.go
	providerSettings func() *config.Config // routes_models.go
	// catalog serves GET /v1/models. Optional.
	catalog func(ctx context.Context, detect string) ModelCatalog
	// defaultModel picks a model for agents created without one. Optional.
	defaultModel func(ctx context.Context, provider string) (string, error)
	notAPerson   func(*http.Request) string // see SetPersonCheck
	programLimit ProgramLimit               // see SetProgramLimit
	programOf    func(*http.Request) string // see SetProgramFlags
	programFlags func(context.Context, *core.Task, string) ([]string, error)
	ceilingKey   string
	unread       unread
	programs     programsSessions
	// compact serves POST /v1/sessions/{id}/compact. Optional.
	compact SessionCompactor
	// sessionHooks runs the SessionEnd and Notification hooks.
	modelSwitch ModelSwitchHooks
	// EventsPending reports that this server still has events of a task to
	// store. Optional.
	EventsPending func(taskID string) bool
	// StopUnstored stops a task that runs in this process although the store
	// does not take it, and stores it later. Optional.
	StopUnstored func(taskID string) bool
	// Interrupted hears how a turn is stopped, before CancelTask. Optional.
	Interrupted  func(taskID string, by InterruptedBy)
	sessionHooks func(context.Context, string, SessionHookRequest) (*SessionHookResult, error)
	// extensions serves GET /v1/skills and GET /v1/mcp. Optional.
	extensions Extensions
	shells     *runtime.Shells
	teamTasks  TeamTasks
	modes      *runtime.Modes
	goalCheck  GoalChecker
	// GoalKept hears of a goal that the server is to drive from now on.
	GoalKept func(sessionID string)
	// Aside answers POST /v1/sessions/{id}/aside.
	Aside AsideAsker
	notes *notificationHub
	// effectiveMode is the permission mode of a session's turns.
	effectiveMode func(ctx context.Context, s *core.Session) core.PermissionMode
	// controlSocket names a session's control socket (per-user daemon).
	controlSocket func(sessionID string) (string, error)
	// remote serves the remote-host routes (PRDs 011, 012). Optional.
	remote RemoteHosts
	// consuming reports whether this server consumes a session's fabric
	// inbox (PRD-014). Optional.
	consuming func(sessionID string) bool
	// workflows serves the workflow-run routes (PRD-024). Optional.
	workflows Workflows
	// schedules serves the schedule routes (PRD-063). Optional.
	schedules Schedules
	// turns orders the turns of a session (PRD-065). Optional.
	turns TurnGate
	// rewinder serves the rewind routes (PRD-059). Optional.
	rewinder Rewinder
	// cleanup serves GET /v1/cleanup, and viewed hears which session a
	// terminal opened. Optional.
	cleanup func(context.Context) *core.CleanupPlan
	viewed  func(sessionID string)
	// purge serves /v1/purge. Optional.
	purge func(ctx context.Context, path string, items []string) (*core.PurgePlan, error)
	// daemon reports the build and activity and accepts a handover
	// (PRD-052). Optional: a plain server has none.
	daemon *DaemonControl
}

// DaemonControl is what the per-user daemon tells clients about itself and
// lets them ask of it (PRD-052).
type DaemonControl struct {
	// BuildID is "" until it is known.
	BuildID func() string
	// Activity counts running tasks and running background shells.
	Activity func() (tasks, backgroundShells int)
	// Unsaved says why a conversation is in memory only and would be lost with
	// the daemon, and what to do about it, or "".
	Unsaved func() (reason, remedy string)
	// Handover asks the daemon to exit once nothing runs, so the next
	// client starts the newer binary. It reports whether it was already
	// asked.
	Handover func() (already bool)
	// Draining reports that a handover ends the daemon now: new tasks and
	// runs are refused with 503 daemon_handover, for the next one to take.
	Draining func() bool
}

// handoverRetryMS is the retry_after_ms of a refusal while draining.
const handoverRetryMS = 2000

// Draining reports that a handover ends the daemon now.
//
//go:noinline
func (s *Server) Draining() bool {
	return s.daemon != nil && s.daemon.Draining != nil && s.daemon.Draining()
}

// refuseWhileDraining answers 503 daemon_handover when a handover ends
// the daemon (PRD-052); the client waits and retries against the next one.
func (s *Server) refuseWhileDraining(w http.ResponseWriter, r *http.Request) bool {
	if !s.Draining() {
		return false
	}
	body := errorBody("daemon_handover", "the daemon is switching to another version; retry shortly")
	body["error"].(map[string]any)["retry_after_ms"] = handoverRetryMS
	calls.SetHeader(w.Header(), "Retry-After", "2")
	writeJSON(w, http.StatusServiceUnavailable, body)
	return true
}

// SetDaemonControl installs the daemon's identity and handover.
func (s *Server) SetDaemonControl(d *DaemonControl) { s.daemon = d }

// SetFabricConsuming makes GET /v1/fabric/sessions report, per session,
// whether this server consumes its inbox.
func (s *Server) SetFabricConsuming(fn func(sessionID string) bool) { s.consuming = fn }

// SetControlSocket makes GET /v1/sessions/{id} report the session's
// control-socket address, or why the session has none.
func (s *Server) SetControlSocket(fn func(sessionID string) (string, error)) { s.controlSocket = fn }

// SetEffectiveMode installs what tells the permission mode of a session's turns.
func (s *Server) SetEffectiveMode(fn func(ctx context.Context, x *core.Session) core.PermissionMode) {
	s.effectiveMode = fn
}

// TaskExecutor launches a task in a session. It must return promptly after
// recording the task as ACCEPTED; execution proceeds asynchronously.
type TaskExecutor func(ctx context.Context, taskID string) error

// New constructs the API server with the full route table.
func New(deps Deps) *Server { return newServer(deps) }

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler { return s.mux }

// SetTaskExecutor installs the task launcher.
func (s *Server) SetTaskExecutor(fn TaskExecutor) { s.Exec = fn }

// SetTaskCanceller installs the in-flight cancellation hook.
func (s *Server) SetTaskCanceller(fn func(taskID string)) { s.CancelTask = fn }

// SetModes gives the API the sessions' permission modes, so PATCH
// /v1/sessions/{id} {"permission_mode"} changes a running session's mode.
func (s *Server) SetModes(m *runtime.Modes) { s.modes = m }
