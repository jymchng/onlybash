// Package server assembles the OnlyBash components into a runnable service: store,
// fabric, model provider, executor and the HTTP Agent API.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/fabric"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/remote"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/snapshot"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/internal/teamtask"
	"github.com/jymchng/onlybash/internal/telemetry"
	"github.com/jymchng/onlybash/internal/workflow"
)

// Server is the assembled OnlyBash service.
type Server struct {
	Config   *config.Config
	Store    store.Store
	Fabric   fabric.Fabric
	Provider model.Provider
	// providerErr is why the configured provider could not be built.
	providerErr error
	API         *api.Server
	crashes     *crash.Log
	Logger      *slog.Logger

	providers  *providerSet
	lastSeen   atomic.Int64 // unix nanos of the latest request
	httpServer *http.Server
	// Socket, when set, is served beside the port (see socketOrigin).
	Socket   net.Listener
	stopOnce sync.Once // stopWork
	leaving  *leaving  // workflows of conversations nobody has open
	// budgetCommands are the runs of budgetExceededCommand.
	budgetCommands commandRuns
	closers        []func() error
	executor       *Executor
	ext            *extensions
	shells         *runtime.Shells
	teamTasks      *teamtask.Lists
	cut            []*core.Task // that the last daemon did not live to end
	teams          *teams
	ctl            *controlSockets // per-session control sockets (Options.ControlSockets)
	modes          *runtime.Modes
	modeNotes      modeNotes
	remote         *remoteHub        // remote hosts and mirrors (PRDs 011, 012)
	inbox          *inbox            // fabric inbox consumers (PRD-014)
	workflows      *workflow.Driver  // workflow runs (PRD-018); nil when off
	turns          *turnGates        // per-session turn gate and wakes (PRD-065)
	goals          *goalKeeper       // goals that go on without a terminal (card #544)
	schedules      *scheduler        // scheduled prompts (PRD-063); nil on a shared server
	snapshots      *snapshot.Manager // file snapshots per turn (PRD-059)

	// ended keeps the last request of the newest conversations.
	ended endedTurns

	// telemetry sends usage to the person's own collector; nil while off.
	telemetry *telemetry.Exporter
	exports   string // what it sends where

	// ledger gathers what is spent (PRD-078).
	ledger *ledger

	// cleanupPause runs after each conversation the cleanup deletes.
	cleanupPause func(context.Context)

	// transcripts keeps the conversations that cannot be saved, and disk
	// knows about it.
	transcripts *runtime.Unsaved
	disk        diskHealth
	// sandboxProber remembers which sandbox policies work here (PRD-060).
	sandboxProber *sandbox.Prober
}

// Options control assembly, mainly for tests.
type Options struct {
	// Version is reported by the API.
	Version string
	// LocalProjects honours the project_dir a client sends with a task, so
	// runs get that project's skills and MCP servers. Only the per-user
	// daemon sets it: a shared server must not read paths callers name.
	LocalProjects bool
	// StatePath, when set and no Store or database is given, keeps the
	// in-memory store in this file across restarts (the per-user daemon:
	// ~/.onlybash/daemon/state.json; see store.OpenMemoryFile).
	StatePath string
	// Interrupted says how the last daemon ended when it did not end as it
	// should, and its log; the turns it was running fail with them.
	Interrupted, InterruptedLog string
	// Crashes keeps the stack of a panic in a run or a request. Optional.
	Crashes *crash.Log
	// Store overrides the configured store (tests).
	Store store.Store
	// Fabric overrides the configured fabric (tests).
	Fabric fabric.Fabric
	// Provider overrides the configured model provider (tests).
	Provider model.Provider
	// Logger overrides the default structured logger.
	Logger *slog.Logger
	// ControlSockets gives every session a Unix domain control socket
	// (internal/ctlsock) other agents on this machine can talk to. Only the
	// per-user daemon sets it; ONLYBASH_CONTROL_SOCKETS=0 overrides it.
	ControlSockets bool
	// Remote overrides the remote-host registry (tests); default: the
	// user's settings "remoteHosts".
	Remote *remote.Registry
	// clock overrides the time source of wakes and schedules (tests).
	clock clock
	// leaseTTL is the config's, shorter (tests).
	leaseTTL time.Duration
	// SandboxHelper starts this program as the sandbox helper (see
	// sandbox.HelperCommand). Without it a run whose settings ask for the
	// sandbox fails.
	SandboxHelper []string
}

// New assembles a Server from configuration.
func New(ctx context.Context, cfg *config.Config, opts Options) (*Server, error) {
	if cfg == nil {
		return nil, errors.New("server: nil config")
	}
	if opts.leaseTTL > 0 {
		cfg.LeaseTTL = opts.leaseTTL
	}
	s := &Server{Config: cfg, sandboxProber: sandbox.NewProber(opts.SandboxHelper), cleanupPause: pauseCleaning}
	if opts.Logger != nil {
		s.Logger = opts.Logger
	} else {
		s.Logger = slog.Default()
	}
	s.disk.log = s.Logger
	if low := sandbox.LowLimits(); low != nil {
		sandbox.TakeThreads()
		s.Logger.Warn("this process may have few open files or processes: commands wait for each other when many turns run", "limits", low)
	}
	s.startTelemetry(opts.Version)
	s.transcripts = &runtime.Unsaved{Report: s.disk.failed, Rebuild: s.mendTranscript}
	s.closers = append(s.closers, func() error { // after everything that saves
		if err := s.transcripts.Retry(); err != nil {
			return errs.Errorf("%d conversations could not be saved: %w", s.transcripts.Len(), err)
		}
		return nil
	})

	st, autosaved := opts.Store, false
	var cut []*core.Task // the turns the last daemon did not live to end
	if st == nil {
		var err error
		if cfg.DBURL != "" {
			st, err = store.OpenPostgres(ctx, cfg.DBURL)
			if err != nil {
				return nil, errs.Errorf("open postgres: %w", err)
			}
			s.closers = append(s.closers, st.Close)
		} else if opts.StatePath != "" {
			// The per-user daemon keeps its sessions across restarts,
			// updates and idle exits (see store.OpenMemoryFile), and each
			// session's events in its own log under ~/.onlybash/sessions
			// (PRD-029, like Claude Code's per-session transcripts).
			mem, err := s.openState(ctx, opts.StatePath)
			if mem == nil {
				return nil, errs.Errorf("session state: %w", err)
			}
			if err != nil {
				s.Logger.Warn("session state", "err", err)
			}
			if kept := mem.KeptJournal(); kept != "" {
				s.Logger.Warn("the journal beside the list of conversations belonged to another one: newest changes may be missing", "kept as", kept)
			}
			cut = mem.FinishInterrupted(opts.Interrupted, opts.InterruptedLog, func(t *core.Task, events []*core.Event) string {
				return cutPart(filepath.Join(cfg.DataDir, "sessions", t.SessionID), t.ID, events)
			})
			mem.StartAutosave(ctx, saveEvery, s.saveRound)
			autosaved = true
			st = mem
			s.closers = append(s.closers, st.Close)
		} else {
			st = store.NewMemory()
			s.closers = append(s.closers, st.Close)
		}
	}
	s.finishDeletions(ctx, st)
	s.Store = st
	s.ledger = newLedger(st)
	s.closers = append(s.closers, func() error { s.ledger.flush(); return nil })
	if !autosaved {
		go s.saveTranscripts(ctx)
	}

	fab := opts.Fabric
	if fab == nil {
		keys, err := fabric.ParseKeys(envvar.Get("ONLYBASH_FABRIC_KEYS"))
		if err != nil {
			s.Close()
			return nil, err
		}
		fab, err = fabric.New(fabric.Config{
			MachineID: cfg.MachineID,
			Transport: cfg.Transport,
			NATSURL:   cfg.NATSURL,
			LeaseTTL:  cfg.LeaseTTL,
			Keys:      keys,
		}, st)
		if err != nil {
			s.Close()
			return nil, errs.Errorf("fabric: %w", err)
		}
		s.closers = append(s.closers, fab.Close)
	}
	s.Fabric = fab

	if opts.Provider != nil {
		s.Provider = opts.Provider
	} else {
		p, err := model.NewFromConfig(cfg.ProviderConfig())
		if err != nil {
			// It serves the rest, and takes a provider over once there is one.
			slog.Warn("no model provider is ready; turns fail until the settings have one", "err", err)
			s.providerErr = err
		} else {
			s.Provider = p
		}
	}

	apiSrv := api.New(api.Deps{
		Config:   cfg,
		Store:    s.Store,
		Fabric:   s.Fabric,
		Version:  opts.Version,
		Provider: cfg.Provider,
		Unsaved:  s.transcripts,
		Crashes:  opts.Crashes,
	})
	s.crashes = opts.Crashes
	s.API = apiSrv
	s.ext = newExtensions(opts.Version, opts.LocalProjects)
	s.ext.session = s.session
	s.ext.lsp.Env = func() []string { return sandbox.Environ(s.Config.SecretEnv()) }
	s.closers = append(s.closers, s.ext.close)
	apiSrv.SetExtensions(s.ext)
	// Background shells outlive the turn that started them; stop them last.
	s.shells = runtime.NewShells()
	s.closers = append([]func() error{func() error { s.shells.Close(); return nil }}, s.closers...)
	apiSrv.SetShells(s.shells)
	s.teamTasks, s.teams = newTeamTasks(), newTeams()
	apiSrv.SetTeamTasks(s)
	s.modes = s.newModes()
	s.closers = append(s.closers, s.modes.Close)
	apiSrv.SetModes(s.modes)
	s.turns = newTurnGates(s, opts.clock)
	apiSrv.SetTurnGate(s.turns)
	s.goals = newGoalKeeper(s, opts.clock)
	apiSrv.GoalKept = s.goals.handedOver
	if s.schedules = newScheduler(s, opts.clock); s.schedules != nil {
		apiSrv.SetSchedules(s.schedules) // Serve starts it
	}
	snaps, err := s.newSnapshots()
	if err != nil {
		s.Close()
		return nil, err
	}
	s.snapshots = snaps
	s.closers = append(s.closers, func() error { snaps.Close(); return nil })
	exec := s.NewExecutor()
	s.executor, s.ext.exec = exec, exec
	if autosaved {
		exec.keepCut(ctx, cut)
		s.cut = cut
		exec.parts = &answerParts{}
	}
	// Wire the executor's change notifications into the API hub so
	// /v1/events/stream subscribers see task/session changes.
	exec.onChange = func(n api.Notification) { apiSrv.PublishNotification(n) }
	apiSrv.SetTaskExecutor(exec.Run)
	apiSrv.SetTaskCanceller(exec.Cancel)
	apiSrv.Interrupted = exec.Interrupted
	apiSrv.EventsPending = func(id string) bool { return exec.active(id) || exec.events.pending(id) }
	apiSrv.StopUnstored = exec.stopUnstored
	s.closers = append(s.closers, func() error { exec.stopsEnd(); return nil })
	apiSrv.SetModelSwitchHooks(exec)
	apiSrv.TaskActive = exec.active
	apiSrv.FlushSpending, apiSrv.ProjectKey = s.ledger.flush, s.spendingProject
	apiSrv.ActiveTasks = exec.Active
	apiSrv.SetSessionCompactor(exec.CompactSession)
	apiSrv.Subtask = exec.Subtask
	apiSrv.SetSessionHooks(exec.SessionHook)
	apiSrv.SetGoalChecker(exec.CheckGoal)
	apiSrv.Aside = exec.Aside
	apiSrv.SetRewinder(&rewinder{srv: s})
	apiSrv.SetCleanup(s.CleanupPlan, s.noteUse)
	if opts.LocalProjects {
		apiSrv.SetPurge(s.Purge)
	}
	s.providers = newProviderSet(s)
	config.SweepPastedImages()
	apiSrv.SetProviderSettings(s.settings)
	apiSrv.SetModelCatalog(s.providers.Catalog)
	apiSrv.SetDefaultModel(s.providers.defaultModel)
	apiSrv.SetPersonCheck(notAPerson)
	apiSrv.SetProgramLimit(s.executor.programLimit, metaModeCeiling)
	apiSrv.SetProgramFlags(s.executor.programOf, s.executor.programFlags)
	apiSrv.SetEffectiveMode(s.executor.ownMode)
	reg := opts.Remote
	if reg == nil {
		reg = remote.FromSettings()
	}
	if reg.Version == "" {
		reg.Version = opts.Version
	}
	s.remote = newRemoteHub(s, reg)
	apiSrv.SetRemoteHosts(s.remote)
	s.closers = append(s.closers, s.remote.close)
	s.remote.startFollowers(ctx)
	if opts.ControlSockets && controlSocketsEnabled() {
		s.startControlSockets()
	}
	s.startInbox(ctx)
	s.startWorkflows(ctx)
	s.shells.SetOnNotice(s.turns.poke)
	s.leaving = newLeaving(s)
	s.closers = append(s.closers, s.leaving.close)
	s.watchAbandoned()
	return s, nil
}

// Handler exposes the HTTP handler (useful for tests).
func (s *Server) Handler() http.Handler { return s.API.Handler() }

// ListenAndServe runs the HTTP server until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.Config.APIAddr)
	if err != nil {
		return errs.Errorf("listen %s: %w", s.Config.APIAddr, err)
	}
	return s.Serve(ctx, ln)
}

// Serve runs the HTTP server on an existing listener.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	s.touch()
	s.schedules.start()
	s.goals.start()
	h := s.Handler()
	s.httpServer = &http.Server{
		ConnContext: rememberOrigin,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.touch()
			h.ServeHTTP(w, r)
		}),
		// Long enough for a client on a computer that has too much to do. A
		// connection closed under a request reads "reset by peer" there.
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- s.httpServer.Serve(ln) }()
	if s.Socket != nil {
		go func() { _ = s.httpServer.Serve(s.Socket) }()
	}

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		// Shutdown refuses new connections at once and waits for the open
		// ones. Streams end only when told to, or when their turn ends.
		s.httpServer.RegisterOnShutdown(func() { s.API.EndNotificationStreams() })
		stopped := make(chan struct{})
		go func() { s.stopWork(); close(stopped) }()
		_ = s.httpServer.Shutdown(shutCtx)
		<-stopped
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *Server) touch() { s.lastSeen.Store(time.Now().UnixNano()) }

// Activity counts running tasks, with wakes about to start (PRD-065), and
// running background shells (PRD-052).
func (s *Server) Activity() (tasks, backgroundShells int) {
	if s.executor != nil {
		tasks = s.executor.Active()
	}
	tasks += s.turns.pending() + s.goals.pending()
	if s.shells != nil {
		backgroundShells = s.shells.RunningBackground()
	}
	if s.unsaved() {
		tasks++ // the next daemon would not know of it
	}
	return tasks, backgroundShells
}

// HasSchedules reports active schedules, which run only while a daemon does.
func (s *Server) HasSchedules() bool {
	n, _ := s.schedules.Active(context.Background())
	return n > 0
}

// IdleFor is how long the server has had no request, no running task, no wake
// about to start and no background command somebody watches (notify_on). An active schedule keeps it at 0. A connected TUI polls, so an open client keeps it from going idle.
func (s *Server) IdleFor() time.Duration {
	if s.executor != nil && s.executor.Active() > 0 {
		return 0
	}
	if s.turns.pending()+s.goals.pending() > 0 || (s.shells != nil && (s.shells.Watched() > 0 || len(s.shells.RunningScripts()) > 0)) {
		return 0
	}
	if s.workflows != nil && s.workflows.Waiting() > 0 {
		return 0
	}
	if s.HasSchedules() {
		return 0 // a timer in a daemon that exits never fires
	}
	if s.unsaved() {
		return 0
	}
	return time.Since(time.Unix(0, s.lastSeen.Load()))
}

// DataDir returns the configured data directory, creating it if needed.
func (s *Server) DataDir() (string, error) {
	dir := s.Config.DataDir
	if dir == "" {
		dir = ".onlybash"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return "", err
	}
	return abs, nil
}

// stopWork stops the schedules and every running task, once.
func (s *Server) stopWork() {
	s.stopOnce.Do(func() {
		s.goals.close()
		s.schedules.close() // no new turns from here on
		s.turns.close()
		// Workflow runs are paused (daemon_stopped) before their phase tasks
		// are cancelled, so the next start resumes them (PRD-022).
		if s.workflows != nil {
			s.workflows.Shutdown()
		}
		if s.executor != nil {
			s.executor.Close()
			s.budgetCommands.close()
		}
	})
}

// Close releases resources in reverse order.
func (s *Server) Close() error {
	var errs []error
	// Stop in-flight tasks first so they do not keep writing into a data
	// directory the caller may now delete.
	s.stopWork()
	if s.executor != nil {
		s.executor.Close() // again: the first may have run out of time
	}
	if s.API != nil {
		s.API.WaitForStarts()
	}
	for i := len(s.closers) - 1; i >= 0; i-- {
		if err := s.closers[i](); err != nil {
			errs = append(errs, err)
		}
	}
	s.closers = nil
	return errors.Join(errs...)
}
