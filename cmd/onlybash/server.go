package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/account"
	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/daemon"
	"github.com/jymchng/onlybash/internal/netenv"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/server"
)

func init() { serverEntrypoint = serverMain }

// serverEntrypoint is set here and consumed by the CLI dispatcher.
var serverEntrypoint func([]string) int

// runServer starts the OnlyBash API server until interrupted.
func runServer(args []string) error {
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	addr := fs.String("addr", "", "listen address (default :8080)")
	asDaemon := fs.Bool("daemon", false, "run as the per-user daemon (random loopback port, control key, lock file, idle exit)")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if *asDaemon {
		return runDaemon()
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if *addr != "" {
		cfg.APIAddr = *addr
	}
	setupLogger(cfg)
	logDropped(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, err := server.New(ctx, cfg, server.Options{Version: version, SandboxHelper: sandbox.HelperCommand()})
	if err != nil {
		return err
	}
	defer srv.Close()
	srv.StartAgentReaper(ctx, server.AgentReaperInterval)
	srv.StartCleanup(ctx)
	go account.Keep(ctx, config.Home())
	srv.StartSnapshotMaintenance(ctx, server.SnapshotMaintenanceInterval)

	slog.Info("onlybash server listening",
		"addr", cfg.APIAddr,
		"transport", cfg.Transport,
		"provider", cfg.Provider,
		"executor", cfg.Executor,
		"version", version)
	return srv.ListenAndServe(ctx)
}

func logDropped(cfg *config.Config) {
	for _, d := range cfg.Settings().Dropped {
		slog.Warn(d.String())
	}
}

func setupLogger(cfg *config.Config) {
	var lvl slog.Level
	switch cfg.LogLevel {
	case "debug":
		lvl = slog.LevelDebug
	case "warn":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	opts := &slog.HandlerOptions{Level: lvl}
	var h slog.Handler
	if cfg.LogFormat == "text" {
		h = slog.NewTextHandler(os.Stderr, opts)
	} else {
		h = slog.NewJSONHandler(os.Stderr, opts)
	}
	slog.SetDefault(slog.New(h))
}

// runDaemon is `onlybash server --daemon`, started by clients through
// internal/daemon. It listens on a random loopback port, requires the
// control key, advertises itself in daemon.lock and exits when idle.
func runDaemon() error {
	if os.Getenv("ONLYBASH_DAEMON_SPAWNER") != "" {
		// Started by a client: standard output is the log, and standard error
		// is left to the Go runtime (see daemon.StderrPath).
		os.Stderr = os.Stdout
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	setupLogger(cfg)
	logDropped(cfg)
	m := daemon.Manager{Home: config.Home(), Version: version}
	if st := m.Status(context.Background()); st.Running && st.Lock.PID != os.Getpid() {
		slog.Info("another daemon is already running", "pid", st.Lock.PID, "url", st.Lock.URL)
		return nil
	}
	key, err := m.ControlKey()
	if err != nil {
		return err
	}
	cfg.APIToken = key

	successor := false
	defer func() { // last: the store is closed and the lock is gone
		if successor {
			if _, _, err := m.Connect(context.Background(), "onlybash handover"); err != nil {
				slog.Error("handover: the next daemon did not start; schedules wait for the next onlybash", "err", err)
			}
		}
	}()
	// After the lines above: the next daemon must find the home free.
	release, err := m.Hold(context.Background())
	if errors.Is(err, daemon.ErrHeld) {
		if m.Status(context.Background()).Running {
			slog.Info("another daemon is already running")
			return nil
		}
		return err
	}
	if err != nil {
		slog.Warn("this home cannot be locked; two daemons are possible", "err", err)
	} else {
		defer release()
	}
	holds := err == nil
	// What this daemon starts can be told from the programs of the person. The
	// daemon itself speaks for whoever sends it something, also when a command
	// of an agent started it.
	server.MarkDescendants()
	_ = os.Unsetenv(sandbox.InCommand)
	interrupted, interruptedLog := "", ""
	ending := m.LastEnding()
	if e := ending; e != nil && !e.Told {
		slog.Warn("the last daemon ended unexpectedly", "pid", e.PID, "at", e.At, "reason", e.Reason, "log", e.Log)
		interrupted, interruptedLog = e.Why(), e.Log
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv, err := server.New(ctx, cfg, server.Options{Version: version, SandboxHelper: sandbox.HelperCommand(), LocalProjects: true, Interrupted: interrupted, InterruptedLog: interruptedLog, Crashes: &crash.Log{Dir: m.CrashDir(), Version: version}, ControlSockets: true, StatePath: filepath.Join(config.Home(), "daemon", "state.json")})
	if err != nil {
		return err
	}
	defer srv.Close()
	srv.StartAgentReaper(ctx, server.AgentReaperInterval)
	srv.StartCleanup(ctx)
	go account.Keep(ctx, config.Home())
	tidy := server.SnapshotMaintenanceInterval
	if cfg.DaemonIdle > 0 {
		tidy = min(tidy, cfg.DaemonIdle/2) // at least once before it exits
	}
	srv.StartSnapshotMaintenance(ctx, tidy)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	exe, _ := os.Executable()
	m.Exe = exe
	lock := daemon.Lock{
		PID:          os.Getpid(),
		Version:      version,
		URL:          "http://" + ln.Addr().String(),
		StartedAt:    time.Now().UTC(),
		Origin:       "transient",
		SpawnedBy:    daemon.SpawnerFromEnv(),
		LaunchTarget: exe,
		Network:      map[string]string{},
		Telemetry:    srv.Exports(),
		Holds:        holds,
	}
	if holds {
		if l := m.Listen(); l != nil {
			srv.Socket, lock.Socket = l, l.Addr().String()
		}
	}
	for _, s := range netenv.InUse() {
		lock.Network[s.Name] = s.Shown
	}
	if err := m.WriteLock(lock); err != nil {
		_ = ln.Close()
		return err
	}
	// The client that started this daemon waits until it answers: what takes
	// a reading of the whole program comes after.
	var buildID atomic.Value
	buildID.Store("")
	kept := make(chan func(), 1)
	go func() {
		id := daemon.BuildID(exe)
		buildID.Store(id)
		lock.BuildID = id
		if err := m.WriteLock(lock); err != nil {
			slog.Warn("daemon.lock", "err", err)
		}
		kept <- m.KeepLock(lock, key, daemon.LockCheck)
	}()
	defer func() { (<-kept)() }()
	if interrupted != "" {
		m.EndingTold(*ending)
	}

	// A client of another version may ask this daemon to make way (PRD-052): it
	// exits once nothing runs, and the next client's connect starts its binary.
	maxWait := handoverMaxWait()
	give := &handover{activity: srv.Activity, shellMax: maxWait, tick: time.Second, settle: 200 * time.Millisecond, leave: func(shells int) {
		slog.Info("handover: idle; exiting", "background_shells", shells)
		successor = srv.HasSchedules() // no client may come to start the next one
		srv.API.PublishNotification(api.Notification{Type: "daemon.handover", State: "exiting"})
		time.Sleep(200 * time.Millisecond) // let streams send it
		stop()
	}}
	srv.API.SetDaemonControl(&api.DaemonControl{
		BuildID:  func() string { return buildID.Load().(string) },
		Activity: srv.Activity,
		Unsaved:  srv.Unsaved,
		Draining: give.refuses,
		Handover: func() bool {
			already := give.ask(ctx)
			if !already {
				slog.Info("handover requested; exiting once idle", "background_shells_limit", maxWait.String())
			}
			return already
		},
	})
	if cfg.DaemonIdle > 0 {
		go func() {
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					if srv.IdleFor() > cfg.DaemonIdle {
						slog.Info("daemon idle; exiting", "idle", cfg.DaemonIdle.String())
						stop()
						return
					}
				}
			}
		}()
	}
	slog.Info("onlybash daemon listening", "url", "http://"+ln.Addr().String(), "pid", os.Getpid(),
		"provider", cfg.Provider, "version", version, "idle_exit", cfg.DaemonIdle.String())
	return srv.Serve(ctx, ln)
}
