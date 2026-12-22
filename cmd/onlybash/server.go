package main

import (
	"context"
	"flag"
	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/daemon"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/config"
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
	if err := fs.Parse(args); err != nil {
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, err := server.New(ctx, cfg, server.Options{Version: version})
	if err != nil {
		return err
	}
	defer srv.Close()
	srv.StartAgentReaper(ctx, server.AgentReaperInterval)

	slog.Info("onlybash server listening",
		"addr", cfg.APIAddr,
		"transport", cfg.Transport,
		"provider", cfg.Provider,
		"executor", cfg.Executor,
		"version", version)
	return srv.ListenAndServe(ctx)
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
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	setupLogger(cfg)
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv, err := server.New(ctx, cfg, server.Options{Version: version, LocalProjects: true, ControlSockets: true, StatePath: filepath.Join(config.Home(), "daemon", "state.json")})
	if err != nil {
		return err
	}
	defer srv.Close()
	srv.StartAgentReaper(ctx, server.AgentReaperInterval)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	exe, _ := os.Executable()
	buildID := daemon.BuildID(exe)
	lock := daemon.Lock{
		BuildID:      buildID,
		PID:          os.Getpid(),
		Version:      version,
		URL:          "http://" + ln.Addr().String(),
		StartedAt:    time.Now().UTC(),
		Origin:       "transient",
		SpawnedBy:    daemon.SpawnerFromEnv(),
		LaunchTarget: exe,
	}
	if err := m.WriteLock(lock); err != nil {
		_ = ln.Close()
		return err
	}
	defer m.RemoveLock(lock.PID)

	// A newer client may ask this daemon to make way (PRD-052): it exits
	// once nothing runs, and that client's next connect starts its binary.
	var handover sync.Once
	srv.API.SetDaemonControl(&api.DaemonControl{
		BuildID:  buildID,
		Activity: srv.Activity,
		Handover: func() bool {
			already := true
			handover.Do(func() {
				already = false
				slog.Info("handover requested; exiting once idle")
				go func() {
					t := time.NewTicker(time.Second)
					defer t.Stop()
					for {
						select {
						case <-ctx.Done():
							return
						case <-t.C:
							if tasks, shells := srv.Activity(); tasks == 0 && shells == 0 {
								slog.Info("handover: idle; exiting")
								stop()
								return
							}
						}
					}
				}()
			})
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
	slog.Info("onlybash daemon listening", "url", lock.URL, "pid", lock.PID,
		"provider", cfg.Provider, "version", version, "idle_exit", cfg.DaemonIdle.String())
	return srv.Serve(ctx, ln)
}
