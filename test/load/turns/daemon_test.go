//go:build load && linux

package turns

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/sandbox"
	"github.com/jymchng/onlybash/internal/server"
)

// daemonEnv makes this test binary the daemon under load, assembled as
// `onlybash server --daemon` assembles it, plus an address that answers what
// the load needs to know about the process. A process of its own keeps the
// model's and the clients' work out of the numbers.
const daemonEnv = "OB_LOAD_DAEMON"

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == sandbox.HelperArg {
		os.Exit(sandbox.RunHelper(os.Args[2:]))
	}
	if os.Getenv(daemonEnv) != "" {
		if err := runDaemon(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// addresses is the first line the daemon prints.
type addresses struct {
	API  string `json:"api"`
	Info string `json:"info"`
}

// stats are what the daemon knows about itself.
type stats struct {
	Goroutines int
	HeapLive   uint64 // after a collection, when asked for with ?gc=1
	Stacks     uint64
	Allocs     uint64  // objects, since the start
	AllocBytes uint64  // since the start
	LockWait   float64 // seconds goroutines waited for mutexes
	CPU        float64 // seconds, user and system, children apart
	ChildCPU   float64
	Writes     uint64 // write system calls
	Turns      int    // running now
}

func readStats() (s stats) {
	sample := []metrics.Sample{{Name: "/gc/heap/allocs:objects"}, {Name: "/gc/heap/allocs:bytes"}, {Name: "/sync/mutex/wait/total:seconds"}}
	metrics.Read(sample)
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	var ru, kids syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)
	_ = syscall.Getrusage(syscall.RUSAGE_CHILDREN, &kids)
	cpu := func(r syscall.Rusage) float64 {
		return time.Duration(r.Utime.Nano() + r.Stime.Nano()).Seconds()
	}
	io, _ := os.ReadFile("/proc/self/io")
	fmt.Sscanf(string(io), "rchar: %d\nwchar: %d\nsyscr: %d\nsyscw: %d", new(int), new(int), new(int), &s.Writes)
	s.Goroutines, s.HeapLive, s.Stacks = runtime.NumGoroutine(), m.HeapAlloc, m.StackInuse
	s.Allocs, s.AllocBytes, s.LockWait = sample[0].Value.Uint64(), sample[1].Value.Uint64(), sample[2].Value.Float64()
	s.CPU, s.ChildCPU = cpu(ru), cpu(kids)
	return s
}

func runDaemon() error {
	if n, _ := strconv.Atoi(os.Getenv("OB_LOAD_LOCKS")); n > 0 {
		runtime.SetMutexProfileFraction(n)
		runtime.SetBlockProfileRate(100_000)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer stop()
	srv, err := server.New(ctx, cfg, server.Options{Version: "load", SandboxHelper: sandbox.HelperCommand(), LocalProjects: true, ControlSockets: true,
		StatePath: filepath.Join(config.Home(), "daemon", "state.json")})
	if err != nil {
		return err
	}
	defer srv.Close()
	srv.StartAgentReaper(ctx, server.AgentReaperInterval)
	srv.StartSnapshotMaintenance(ctx, server.SnapshotMaintenanceInterval)

	http.HandleFunc("/stats", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("gc") != "" {
			debug.FreeOSMemory()
		}
		s := readStats()
		s.Turns, _ = srv.Activity()
		_ = json.NewEncoder(w).Encode(s)
	})
	// Ends when the task has: asking the API again and again would be load of
	// its own.
	http.HandleFunc("/wait", func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			t, err := srv.Store.GetTask(r.Context(), r.URL.Query().Get("task"))
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if t.State.Terminal() {
				_ = json.NewEncoder(w).Encode(t)
				return
			}
			time.Sleep(250 * time.Millisecond) // rarely: hundreds ask, and the store is what the turns wait for
		}
	})
	info, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	go func() { _ = http.Serve(info, nil) }()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	if err := json.NewEncoder(os.Stdout).Encode(addresses{API: "http://" + ln.Addr().String(), Info: "http://" + info.Addr().String()}); err != nil {
		return err
	}
	return srv.Serve(ctx, ln)
}
