//go:build load && linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
	"github.com/jymchng/onlybash/test/load/hook"
)

const eventsPerTask, tasksPerSession = 50, 2

// target is a process that is measured.
type target struct {
	name, addr, token string
	dir               string // of its counters
	cmd               *exec.Cmd
	n                 int
	agent             string
	sessions, tasks   []string // finished ones, to read
	held              string   // a task that goes on until the end
}

// seed writes the state a daemon starts from: sessions with their finished
// tasks and events.
func seed(home string, sessions int) error {
	ctx := context.Background()
	root := filepath.Join(home, "sessions")
	m, err := store.OpenMemoryFile(filepath.Join(home, "daemon", "state.json"))
	if err != nil {
		return err
	}
	logs := store.NewSessionLogs(root, 0)
	at := time.Now().UTC().Add(-time.Hour)
	if err := m.CreateAgent(ctx, &core.Agent{ID: "agt_load", Name: "load", Version: 1, CreatedAt: at}); err != nil {
		return err
	}
	for i := range sessions {
		at = at.Add(time.Second / 2)
		sid := fmt.Sprintf("ses_load%06d", i)
		if err := m.CreateSession(ctx, &core.Session{ID: sid, AgentID: "agt_load", MachineID: "load", Model: "standin-1", Provider: "standin",
			Title: "Session " + strconv.Itoa(i), Status: core.SessionStopped, Version: 1, Workspace: "/tmp/project", CreatedAt: at, UpdatedAt: at}); err != nil {
			return err
		}
		for j := range tasksPerSession {
			id := fmt.Sprintf("tsk_load%06d_%d", i, j)
			if err := m.CreateTask(ctx, &core.Task{ID: id, AgentID: "agt_load", SessionID: sid, State: core.TaskCompleted, Version: 3,
				Input: "Explain what this function does.", Result: strings.Repeat("It adds the two numbers. ", 20),
				Metadata: map[string]string{"project_dir": "/tmp/project"}, CreatedAt: at, StartedAt: &at, FinishedAt: &at}); err != nil {
				return err
			}
			evs := make([]*core.Event, eventsPerTask)
			for k := range evs {
				evs[k] = &core.Event{ID: fmt.Sprintf("evt_%d_%d_%d", i, j, k), TaskID: id, SessionID: sid, Seq: int64(k + 1), Type: "tool.end", At: at,
					Data: map[string]any{"tool": "bash", "turn": k, "output": strings.Repeat("ok  package/of/the/project 0.01s\n", 5)}}
			}
			evs[eventsPerTask-1].Type = "task.completed"
			if err := logs.AppendAll(sid, evs); err != nil {
				return err
			}
		}
	}
	return m.Close()
}

// startDaemon runs bin as the per-user daemon in a home of its own.
func startDaemon(name, bin, dir string, procs, sessions int, model string) (*target, error) {
	home := filepath.Join(dir, "home", ".onlybash")
	if err := os.MkdirAll(filepath.Join(home, "daemon"), 0o700); err != nil {
		return nil, err
	}
	settings := fmt.Sprintf(`{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"http://%s/v1","model":"standin-1"}}}`, model)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		return nil, err
	}
	if err := seed(home, sessions); err != nil {
		return nil, fmt.Errorf("seed: %w", err)
	}
	t := &target{name: name, dir: dir, agent: "agt_load"}
	for i := range sessions {
		t.sessions = append(t.sessions, fmt.Sprintf("ses_load%06d", i))
		t.tasks = append(t.tasks, fmt.Sprintf("tsk_load%06d_0", i))
	}
	t.cmd = exec.Command(bin, "server", "--daemon")
	t.cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + filepath.Dir(home), "ONLYBASH_HOME=" + home, "OB_CAPPED=" + os.Getenv("OB_CAPPED"),
		"GOMAXPROCS=" + strconv.Itoa(procs), "ONLYBASH_LOAD_DIR=" + dir, "ONLYBASH_SOCKET_DIR=" + filepath.Join(dir, "s"), "ONLYBASH_LOG_LEVEL=" + *logLevel}
	log, err := os.Create(filepath.Join(dir, "log"))
	if err != nil {
		return nil, err
	}
	defer log.Close()
	t.cmd.Stderr = log
	if err := t.start(); err != nil {
		return nil, err
	}
	for range 600 {
		var lock struct {
			URL string `json:"url"`
			PID int    `json:"pid"`
		}
		b, _ := os.ReadFile(filepath.Join(home, "daemon.lock"))
		key, _ := os.ReadFile(filepath.Join(home, "daemon", "control.key"))
		if json.Unmarshal(b, &lock) == nil && lock.PID == t.cmd.Process.Pid {
			t.addr, t.token = strings.TrimPrefix(lock.URL, "http://"), strings.TrimSpace(string(key))
			return t, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.stop()
	return nil, errors.New(name + ": the daemon does not start; see " + log.Name())
}

func (t *target) start() error {
	t.cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	return t.cmd.Start()
}

func (t *target) stop() {
	_ = t.cmd.Process.Signal(syscall.SIGTERM)
	done := time.AfterFunc(3*time.Second, func() { _ = t.cmd.Process.Kill() })
	_ = t.cmd.Wait()
	done.Stop()
}

// startEmpty runs a server that answers "ok" and nothing else: the most this
// machine and net/http can do.
func startEmpty(dir string, procs int) (*target, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	t := &target{name: "empty", dir: dir, cmd: exec.Command(self)}
	t.cmd.Env = []string{"ONLYBASH_LOAD_EMPTY=1", "ONLYBASH_LOAD_DIR=" + dir, "OB_CAPPED=" + os.Getenv("OB_CAPPED"), "GOMAXPROCS=" + strconv.Itoa(procs)}
	if err := t.start(); err != nil {
		return nil, err
	}
	for range 200 {
		if b, err := os.ReadFile(filepath.Join(dir, "addr")); err == nil && len(b) > 0 {
			t.addr = string(b)
			return t, nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.stop()
	return nil, errors.New("the empty server does not start")
}

func serveEmpty() error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	name := filepath.Join(os.Getenv("ONLYBASH_LOAD_DIR"), "addr")
	if err := os.WriteFile(name+".tmp", []byte(ln.Addr().String()), 0o600); err != nil {
		return err
	}
	if err := os.Rename(name+".tmp", name); err != nil {
		return err
	}
	return http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) }))
}

func (t *target) counters() (c hook.Counters, err error) {
	t.n++
	name := filepath.Join(t.dir, strconv.Itoa(t.cmd.Process.Pid)+".json")
	if err := t.cmd.Process.Signal(syscall.SIGUSR1); err != nil {
		return c, err
	}
	for range 5000 {
		if b, err := os.ReadFile(name); err == nil && json.Unmarshal(b, &c) == nil && c.N == t.n {
			return c, nil
		}
		time.Sleep(time.Millisecond)
	}
	return c, errors.New(t.name + ": no counters; was it built with -tags load?")
}

// profile starts the profiles; the returned function writes them as
// <to>.cpu, .mutex, .block and .allocs.
func (t *target) profile(to string) func() error {
	base := filepath.Join(t.dir, strconv.Itoa(t.cmd.Process.Pid))
	_ = t.cmd.Process.Signal(syscall.SIGUSR2)
	return func() error {
		_ = t.cmd.Process.Signal(syscall.SIGUSR2)
		for range 5000 {
			if os.Remove(base+".profiled") == nil {
				for _, k := range []string{".cpu", ".mutex", ".block", ".allocs"} {
					b, err := os.ReadFile(base + k)
					if err == nil {
						err = os.WriteFile(to+k, b, 0o644)
					}
					if err != nil {
						return err
					}
				}
				return nil
			}
			time.Sleep(time.Millisecond)
		}
		return errors.New("no profiles")
	}
}

// memory is what the process holds now and the most it held, in MB.
func (t *target) memory() (now, peak int) {
	b, _ := os.ReadFile(fmt.Sprintf("/proc/%d/status", t.cmd.Process.Pid))
	for l := range strings.Lines(string(b)) {
		f := strings.Fields(l)
		if len(f) > 1 && (f[0] == "VmRSS:" || f[0] == "VmHWM:") {
			kb, _ := strconv.Atoi(f[1])
			if f[0] == "VmRSS:" {
				now = kb >> 10
			} else {
				peak = kb >> 10
			}
		}
	}
	return now, peak
}

// standIn is a model on loopback: it answers every request with a few deltas,
// and one that says holdPrompt never.
const holdPrompt = "HOLD-THIS-TURN"

var modelCalls atomic.Int64

func standIn() (addr string, err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"standin-1","object":"model"}]}`))
	})
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		modelCalls.Add(1)
		var b strings.Builder
		_, _ = copyBody(&b, r)
		w.Header().Set("Content-Type", "text/event-stream")
		if strings.Contains(b.String(), holdPrompt) {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		const frame = `data: {"id":"x","object":"chat.completion.chunk","model":"standin-1","choices":[{"index":0,"delta":%s,"finish_reason":%s}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}}` + "\n\n"
		for i := range 10 {
			fmt.Fprintf(w, frame, fmt.Sprintf(`{"role":"assistant","content":"word %d "}`, i), "null")
			w.(http.Flusher).Flush()
		}
		fmt.Fprintf(w, frame, "{}", `"stop"`)
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	go func() { _ = http.Serve(ln, mux) }()
	return ln.Addr().String(), nil
}
