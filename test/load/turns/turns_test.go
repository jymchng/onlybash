//go:build load && linux

// Package turns measures what OnlyBash adds to a turn when many run at the
// same time: sessions, each with a streamed model answer, on one daemon.
//
//	go test -tags load -run TestTurns -v ./test/load/turns -load.turns 1,10,100,500
//
// Nothing leaves the machine: the model is a stand-in in this process, the
// daemon a process of its own.
package turns

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/pprof"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

var (
	flagTurns    = flag.String("load.turns", "1,10,100", "how many turns run at the same time, one row each")
	flagRounds   = flag.Int("load.rounds", 3, "turns each session runs, one after the other")
	flagHTTP     = flag.String("load.http", "1,2", "HTTP versions of the model")
	flagTools    = flag.String("load.tool", "false,true", "whether a turn runs a command")
	flagProjects = flag.Int("load.projects", 0, "project folders the sessions share; 0: none, so no file snapshots")
	flagWatch    = flag.Bool("load.watch", false, "a client follows the events of each turn")
	flagChunks   = flag.Int("load.chunks", 40, "pieces of an answer")
	flagEvery    = flag.Duration("load.every", 50*time.Millisecond, "time between two pieces")
	flagCancel   = flag.Bool("load.cancel", false, "also cancel every other turn half way, while the rest go on")
	flagStall    = flag.Duration("load.stall", 20*time.Second, "stop, with every goroutine's stack, when no turn makes progress for this long")
	flagStacks   = flag.String("load.stacks", "", "folder for the stacks of a stall (default: the system's for temporary files)")
	flagSettle   = flag.Bool("load.settle", false, "wait at the end until the unused connections to the model are closed (90 s), and say what is left")
	flagProfiles = flag.String("load.profiles", "", "folder for the daemon's profiles")
	flagName     = flag.String("load.name", "", "first column of the table, to tell builds apart")
	flagDB       = flag.String("load.db", "", "PostgreSQL URL of a database to use up, in place of the per-user store")
	flagAPI      = flag.Int("load.api", 0, "clients that read the API, one request after the other, while the turns run")
	flagMaxAdded = flag.Duration("load.max", 0, "fail when p95 of what is added to a turn is above this")
	flagMaxAlloc = flag.Int("load.allocs.max", 0, "fail when a turn allocates more often than this; unlike times, it is the same on a busy machine")
	flagMaxBytes = flag.Int("load.written.max", 0, "fail when the daemon writes more kB than this for each turn")
)

func list(s string) []string { return strings.Split(s, ",") }

func TestTurns(t *testing.T) {
	fmt.Println("| build | HTTP | command | turns at once | turns/s | start p50 / p95 | first text p50 / p95 | end p50 / p95 | turn added p50 / p95 / max | CPU per turn | of it commands | allocations per turn | lock waits per turn | writes per turn | connections | peak memory | live per turn | threads | goroutines busy / after | files busy / after | live memory before / after |")
	fmt.Println("|" + strings.Repeat("---|", 21))
	for _, version := range list(*flagHTTP) {
		for _, tool := range list(*flagTools) {
			for _, n := range list(*flagTurns) {
				turns, err := strconv.Atoi(n)
				if err != nil {
					t.Fatal(err)
				}
				t.Run(fmt.Sprintf("http%s/tool=%s/%d", version, tool, turns), func(t *testing.T) { measure(t, version, tool == "true", turns) })
			}
		}
	}
}

// daemon is the process under load.
type daemon struct {
	t *testing.T
	addresses
	pid     int
	env     []string
	stop    func()
	home    string
	client  *http.Client
	mu      sync.Mutex
	sent    []time.Duration // from the storing of an event to a client that watches
	refused atomic.Int64    // requests that were sent again
	late    sync.Once       // the stacks of a turn whose end came late are saved
	db      *database       // nil without -load.db
}

func startDaemon(t *testing.T, m *standin) *daemon {
	d := &daemon{t: t, home: t.TempDir(), client: &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 1000}}}
	dsn := ""
	if *flagDB != "" {
		d.db = startDatabase(t, *flagDB)
		dsn = d.db.URL
	}
	state := filepath.Join(d.home, ".onlybash")
	write := func(name string, data []byte) string {
		path := filepath.Join(state, name)
		if err := os.MkdirAll(state, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("settings.json", fmt.Appendf(nil, `{"provider":"standin","providers":{"standin":{"api":"openai","auth":"none","baseUrl":"%s/v1","model":"standin-1"}}}`, m.URL))
	cert := write("standin.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: m.Certificate().Raw}))

	d.env = append(os.Environ(), daemonEnv+"=1", "HOME="+d.home, "ONLYBASH_HOME="+state, "SSL_CERT_FILE="+cert, "ONLYBASH_DB_URL="+dsn, "OB_LOAD_DB="+*flagDB)
	if *flagProfiles != "" {
		d.env = append(d.env, "OB_LOAD_LOCKS=20")
	}
	d.launch()
	t.Cleanup(func() { d.stop() })
	return d
}

// launch starts the process; stop ends it as `onlybash restart` does.
func (d *daemon) launch() {
	t := d.t
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self)
	cmd.Env = d.env
	log, err := os.Create(filepath.Join(d.home, "log"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	d.pid = cmd.Process.Pid
	d.stop = sync.OnceFunc(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		kill := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
		defer kill.Stop()
		_ = cmd.Wait()
		if t.Failed() {
			raw, _ := os.ReadFile(log.Name())
			d.saveStacks("failed-log", raw)
			t.Logf("the end of the daemon's log:\n%s", raw[max(0, len(raw)-4000):])
		}
	})
	line, err := bufio.NewReader(out).ReadBytes('\n')
	if err != nil || json.Unmarshal(line, &d.addresses) != nil {
		raw, _ := os.ReadFile(log.Name())
		t.Fatalf("the daemon did not start: %v %s\n%s", err, line, raw)
	}
}

var errRefused = errors.New("503 overloaded")

// call sends one request and decodes the answer into out. As OnlyBash's client
// it sends it again when the daemon has too much to do, and, with -load.db.cut,
// when it failed: as people and scripts do.
func (d *daemon) call(method, url string, in, out any) error {
	key := core.NewID("req_")
	for end := time.Now().Add(5 * time.Minute); ; {
		err := d.callOnce(method, url, key, in, out)
		if err == nil || !errors.Is(err, errRefused) && *flagDBCut == 0 || time.Now().After(end) {
			return err
		}
		d.refused.Add(1)
		time.Sleep(time.Second + rand.N(2*time.Second))
	}
}

func (d *daemon) callOnce(method, url, key string, in, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return err
	}
	if method == "POST" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusServiceUnavailable && bytes.Contains(raw, []byte(`"overloaded"`)) {
		return errRefused
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s %s", method, url, resp.Status, raw)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (d *daemon) stats(collect bool) stats {
	d.t.Helper()
	var s stats
	u := d.Info + "/stats"
	if collect {
		u += "?gc=1"
	}
	if err := d.call("GET", u, nil, &s); err != nil {
		d.t.Fatal(err)
	}
	return s
}

func (d *daemon) files() int {
	fds, _ := os.ReadDir(fmt.Sprintf("/proc/%d/fd", d.pid))
	return len(fds)
}

func (d *daemon) threads() int {
	ts, _ := os.ReadDir(fmt.Sprintf("/proc/%d/task", d.pid))
	return len(ts)
}

func (d *daemon) memory() int {
	raw, _ := os.ReadFile(fmt.Sprintf("/proc/%d/statm", d.pid))
	var size, rss int
	fmt.Sscan(string(raw), &size, &rss)
	return rss * os.Getpagesize()
}

func (d *daemon) profile(name, query string) {
	resp, err := d.client.Get(d.Info + "/debug/pprof/" + query)
	if err != nil {
		d.t.Error(err)
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if err := os.MkdirAll(*flagProfiles, 0o755); err != nil {
		d.t.Error(err)
	}
	if err := os.WriteFile(filepath.Join(*flagProfiles, name+".pb.gz"), raw, 0o644); err != nil {
		d.t.Error(err)
	}
}

// guard ends the daemon when no turn has made progress for as long as
// -load.stall, and says what the goroutines of both sides wait for. The full
// stacks go to files in -load.stacks. The result stops it.
func (d *daemon) guard(m *standin) (stop func()) {
	end, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		last, since, longest := int64(-1), time.Now(), time.Duration(0)
		defer func() { fmt.Printf("  longest time without progress of any turn: %s\n", longest.Round(time.Second)) }()
		for {
			select {
			case <-end:
				return
			case <-time.After(time.Second):
			}
			longest = max(longest, time.Since(since))
			if now := m.progress.Load(); now != last {
				last, since = now, time.Now()
			} else if time.Since(since) > *flagStall {
				d.stalled(m)
				return
			}
		}
	}()
	return func() {
		close(end)
		<-ended // the stacks are saved before the daemon's folder goes
	}
}

func (d *daemon) stalled(m *standin) {
	var own bytes.Buffer
	_ = pprof.Lookup("goroutine").WriteTo(&own, 1)
	grouped := d.grouped()
	d.t.Errorf("no turn made progress for %s (%d requests, %d connections open, %d answers held). The daemon's goroutines:\n%.15000s\nThe load's own:\n%.6000s",
		*flagStall, m.requests.Load(), m.open.Load(), m.held.Load(), grouped, own.Bytes())
	_ = syscall.Kill(d.pid, syscall.SIGQUIT) // every stack goes to its log
	time.Sleep(5 * time.Second)
	log, _ := os.ReadFile(filepath.Join(d.home, "log"))
	d.saveStacks("stall-log", log)
	d.saveStacks("stall-grouped", grouped)
	d.saveStacks("stall-load", own.Bytes())
}

// grouped is what the daemon's goroutines wait for, equal ones together.
func (d *daemon) grouped() []byte {
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(d.Info + "/debug/pprof/goroutine?debug=1")
	if err != nil {
		return []byte(err.Error())
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return raw
}

func (d *daemon) saveStacks(name string, data []byte) {
	dir := *flagStacks
	if dir == "" {
		dir = os.TempDir()
	}
	path := filepath.Join(dir, fmt.Sprintf("turns-%d-%s.txt", d.pid, name))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}
	fmt.Fprintln(os.Stderr, "stacks:", path)
}

// added is what one turn took beyond the model's own time.
type added struct {
	start time.Duration // from the prompt to the first request at the model
	first time.Duration // from the model's first text to the event with it
	end   time.Duration // from the model's last byte to the end of the task
	whole time.Duration // all of the turn but the model's own time
}

// session is one conversation; its turns follow each other.
type session struct {
	d       *daemon
	m       *standin
	agent   string
	id      string
	project string
	name    string
	n       int
	pad     int // bytes added to each prompt
}

// turn sends a prompt and waits for its end.
func (s *session) turn() (added, error) {
	s.n++
	id := fmt.Sprintf("%s%s-%d", mark, s.name, s.n)
	in := map[string]any{"input": id + " go on." + strings.Repeat(" word", s.pad/5), "session_id": s.id, "metadata": map[string]string{"interactive": "true"}}
	if s.project != "" {
		in["metadata"].(map[string]string)["project_dir"] = s.project
	}
	sent := time.Now()
	var ref struct {
		TaskID string `json:"task_id"`
	}
	if err := s.d.call("POST", s.d.API+"/v1/agents/"+s.agent+"/tasks", in, &ref); err != nil {
		return added{}, err
	}
	var seen time.Time // the first text at the client
	if *flagWatch {
		if err := s.watch(ref.TaskID, &seen); err != nil && *flagDBCut == 0 {
			return added{}, err
		}
	}
	// Asking whether the turn is over waits for the store's lock as the turn
	// does: not before it can be.
	time.Sleep(time.Until(sent.Add(time.Duration(s.m.chunks) * s.m.every)))
	var task core.Task
	err := s.d.call("GET", s.d.Info+"/wait?task="+url.QueryEscape(ref.TaskID), nil, &task)
	if err != nil {
		return added{}, err
	}
	s.m.progress.Add(1)
	s.id = task.SessionID
	at, ok := s.m.take(id)
	if task.State != core.TaskCompleted || !ok {
		return added{}, fmt.Errorf("%s ended %s: %s (asked the model: %v)", id, task.State, task.Error, ok)
	}
	if want := strings.Repeat("some words, ", s.m.chunks); task.Result != want {
		return added{}, fmt.Errorf("%s answered %q", id, task.Result)
	}
	var page struct {
		Events []core.Event `json:"events"`
	}
	var ended time.Time // the state is saved and clients are told
	late := time.AfterFunc(10*time.Second, func() {
		s.d.late.Do(func() { s.d.saveStacks("late", s.d.grouped()) })
	})
	for deadline := time.Now().Add(time.Minute); ended.IsZero() && time.Now().Before(deadline); {
		if err := s.d.call("GET", s.d.API+"/v1/tasks/"+ref.TaskID+"/events?limit=1000", nil, &page); err != nil {
			return added{}, err
		}
		for _, ev := range page.Events {
			switch {
			case ev.Type == "model.delta" && seen.IsZero():
				seen = ev.At
			case ev.Type == "task.completed":
				ended = ev.At
			}
		}
		if ended.IsZero() { // told just after the state is saved
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !late.Stop() {
		fmt.Printf("  the end of %s (%s) was told more than 10 s after its state: %s\n", id, ref.TaskID, ended.Format("15:04:05.000"))
	}
	if seen.IsZero() || ended.IsZero() {
		var types []string
		for _, ev := range page.Events {
			types = append(types, ev.Type)
		}
		return added{}, fmt.Errorf("%s: the events have no text or no end: %s", id, strings.Join(types, ", "))
	}
	if err := inOrder(page.Events, task.Result, s.m.calls > 0); err != nil {
		return added{}, fmt.Errorf("%s: %w", id, err)
	}
	return added{start: at.asked.Sub(sent), first: seen.Sub(at.firstText), end: ended.Sub(at.done), whole: ended.Sub(sent) - at.busy}, nil
}

// inOrder checks that no event of a turn is missing or out of place, however
// many turns were stored beside it. live: the turn ran commands, whose
// live output had numbers and is gone when they end.
func inOrder(events []core.Event, answer string, live bool) error {
	var text strings.Builder
	ended := false
	for i, ev := range events {
		if ev.Seq != int64(i+1) && !(live && i > 0 && ev.Seq > events[i-1].Seq) {
			var all []string
			for _, ev := range events {
				all = append(all, fmt.Sprint(ev.Seq, " ", ev.Type, " ", ev.At.Format("05.000")))
			}
			return fmt.Errorf("event %d has the number %d: %s", i+1, ev.Seq, strings.Join(all, ", "))
		}
		switch ev.Type {
		case "model.delta":
			part, _ := ev.Data["text"].(string)
			text.WriteString(part)
			if ended {
				return errors.New("text after the end")
			}
		case "task.completed":
			ended = true
		}
	}
	if text.String() != answer {
		return fmt.Errorf("the events say %q", text.String())
	}
	return nil
}

// cancel stops a turn half way and says how long that took.
func (s *session) cancel() (time.Duration, error) {
	s.n++
	var ref struct {
		TaskID string `json:"task_id"`
	}
	in := map[string]any{"input": fmt.Sprintf("%s%s-%d go on.", mark, s.name, s.n), "session_id": s.id}
	if err := s.d.call("POST", s.d.API+"/v1/agents/"+s.agent+"/tasks", in, &ref); err != nil {
		return 0, err
	}
	time.Sleep(time.Duration(s.m.chunks) * s.m.every / 2)
	asked := time.Now()
	if err := s.d.call("POST", s.d.API+"/v1/tasks/"+ref.TaskID+"/cancel", nil, nil); err != nil {
		return 0, err
	}
	var task core.Task
	if err := s.d.call("GET", s.d.Info+"/wait?task="+url.QueryEscape(ref.TaskID), nil, &task); err != nil {
		return 0, err
	}
	if task.State != core.TaskCancelled {
		return 0, fmt.Errorf("a cancelled turn ended %s", task.State)
	}
	return time.Since(asked), nil
}

// watch follows a turn's events to its end, as the terminal does.
func (s *session) watch(task string, seen *time.Time) error {
	resp, err := s.d.client.Get(s.d.API + "/v1/tasks/" + task + "/events/stream")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		s.d.delivered(sc.Bytes())
		if seen.IsZero() && bytes.HasPrefix(sc.Bytes(), []byte("data:")) && bytes.Contains(sc.Bytes(), []byte(`"model.delta"`)) {
			*seen = time.Now()
		}
	}
	return sc.Err()
}

func measure(t *testing.T, version string, tool bool, turns int) {
	m := newStandin(t, version == "2", *flagChunks, *flagEvery)
	d := startDaemon(t, m)
	var agent struct {
		ID string `json:"id"`
	}
	if err := d.call("POST", d.API+"/v1/agents", map[string]any{"name": "load", "model": "standin-1", "execution": map[string]any{"permission_mode": "bypassPermissions"}}, &agent); err != nil {
		t.Fatal(err)
	}
	var projects []string
	for i := range *flagProjects {
		dir := filepath.Join(t.TempDir(), fmt.Sprint("project", i))
		if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		for f := range 50 {
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.txt", f)), []byte(strings.Repeat("text\n", 100)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		projects = append(projects, dir)
	}
	kind := "text"
	if tool {
		kind = "tool"
	}
	newSession := func(i int) *session {
		s := &session{d: d, m: m, agent: agent.ID, name: fmt.Sprint(kind, "-", i)}
		if len(projects) > 0 {
			s.project = projects[i%len(projects)]
		}
		return s
	}
	if _, err := newSession(1 << 20).turn(); err != nil { // what only the first turn does
		t.Fatal(err)
	}
	before := d.stats(true)
	conns := m.conns.Load()

	sessions := make([]*session, turns)
	for i := range sessions {
		sessions[i] = newSession(i)
	}
	// round runs n turns of every session, all sessions side by side.
	var all []added
	round := func(n int) {
		var mu sync.Mutex
		var wg sync.WaitGroup
		failed := 0
		defer d.guard(m)()
		for i, s := range sessions {
			wg.Go(func() {
				// Spread over one gap between pieces: people and scripts do
				// not start in the same instant.
				time.Sleep(*flagEvery * time.Duration(i) / time.Duration(turns))
				for range n {
					a, err := s.turn()
					mu.Lock()
					if err != nil {
						if failed++; failed < 10 {
							t.Error(err)
						}
					} else {
						all = append(all, a)
					}
					mu.Unlock()
					if err != nil {
						return
					}
				}
			})
		}
		wg.Wait()
		if failed > 0 {
			t.Fatalf("%d of %d sessions failed", failed, turns)
		}
	}

	stop, sampled := make(chan struct{}), make(chan struct{})
	peak, files, threads := 0, 0, 0
	go func() {
		defer close(sampled)
		for {
			peak, files, threads = max(peak, d.memory()), max(files, d.files()), max(threads, d.threads())
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	var profiling sync.WaitGroup
	label := fmt.Sprintf("%s-http%s-%s-%d", *flagName, version, kind, turns)
	if *flagProfiles != "" {
		secs := max(1, int((time.Duration(*flagRounds**flagChunks) * *flagEvery).Seconds()))
		profiling.Go(func() { d.profile(label+"-cpu", fmt.Sprint("profile?seconds=", secs)) })
		// What the goroutines wait for while the turns start.
		profiling.Go(func() {
			for i := range 4 {
				time.Sleep(time.Second)
				d.profile(fmt.Sprintf("%s-stacks%d", label, i), "goroutine?debug=2")
			}
		})
	}
	d.sent = nil
	reads := d.readers(*flagAPI)
	d.db.traffic(0)
	why := func() string { return "" }
	if d.db != nil {
		why = d.waits()
	}
	share := d.processorShare()
	started := time.Now()
	if *flagDBCut > 0 && d.db != nil {
		half := time.Duration(*flagRounds**flagChunks) * *flagEvery / 2
		time.AfterFunc(half, func() { d.db.setGone(true) })
		time.AfterFunc(half+*flagDBCut, func() { d.db.setGone(false) })
	}
	round(*flagRounds)
	took := time.Since(started)
	fmt.Printf("  requests that were sent again: %d\n", d.refused.Load())
	fmt.Print(reads(), d.delivery(), why(), share())
	d.databaseUsed(len(all), d.stats(false))
	after := d.stats(false)
	close(stop)
	<-sampled
	profiling.Wait()
	if *flagProfiles != "" {
		for _, p := range []string{"mutex", "block", "allocs"} {
			d.profile(label+"-"+p, p)
		}
	}
	measured := all
	usedConns := m.conns.Load() - conns

	// What a running turn holds: every answer stops half way.
	hold := make(chan struct{})
	m.hold.Store(&hold)
	held := make(chan stats, 1)
	go func() {
		defer close(hold)
		for deadline := time.Now().Add(time.Minute); m.held.Load() < int64(turns) && time.Now().Before(deadline); {
			time.Sleep(10 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		held <- d.stats(true)
	}()
	idle := d.stats(true)
	round(1)
	m.hold.Store(nil)
	busy := <-held
	if *flagCancel {
		var mu sync.Mutex
		var wg sync.WaitGroup
		var took []time.Duration
		stop := d.guard(m)
		for i, s := range sessions {
			wg.Go(func() {
				if i%2 == 0 {
					if _, err := s.turn(); err != nil {
						t.Errorf("beside cancelled turns: %v", err)
					}
					return
				}
				d, err := s.cancel()
				if err != nil {
					t.Error(err)
				}
				mu.Lock()
				took = append(took, d)
				mu.Unlock()
			})
		}
		wg.Wait()
		stop()
		slices.Sort(took)
		if len(took) > 0 {
			fmt.Printf("  %d turns cancelled, p95 after %s\n", len(took), took[len(took)*95/100].Round(time.Millisecond))
		}
	}
	if *flagProfiles != "" {
		d.profile(label+"-heap", "heap")
	}
	d.client.CloseIdleConnections() // the load's own
	var end stats
	endFiles := 0
	for range 20 { // connections kept for the next turn may stay
		time.Sleep(250 * time.Millisecond)
		if end, endFiles = d.stats(true), d.files(); end.Goroutines <= before.Goroutines+10 && end.Turns == 0 {
			break
		}
	}

	of := func(field func(added) time.Duration) (p50, p95, most time.Duration) {
		v := make([]time.Duration, len(measured))
		for i, a := range measured {
			v[i] = field(a)
		}
		slices.Sort(v)
		return v[len(v)/2], v[len(v)*95/100], v[len(v)-1]
	}
	s50, s95, _ := of(func(a added) time.Duration { return a.start })
	e50, e95, _ := of(func(a added) time.Duration { return a.end })
	f50, f95, _ := of(func(a added) time.Duration { return a.first })
	w50, w95, wmax := of(func(a added) time.Duration { return a.whole })
	n := float64(len(measured))
	ms := func(d time.Duration) string { return fmt.Sprintf("%.1f", float64(d.Microseconds())/1000) }
	mb := func(b float64) string { return fmt.Sprintf("%.1f MB", b/(1<<20)) }
	fmt.Printf("| %s | %s | %s | %d | %.1f | %s / %s ms | %s / %s ms | %s / %s ms | %s / %s / %s ms | %.2f ms | %.2f ms | %.0f (%.0f kB) | %.2f ms | %.0f | %d | %s | %.0f kB | %d | %d / %d | %d / %d | %s / %s |\n",
		*flagName, version, map[bool]string{true: "yes", false: "no"}[tool], turns, n/took.Seconds(),
		ms(s50), ms(s95), ms(f50), ms(f95), ms(e50), ms(e95), ms(w50), ms(w95), ms(wmax),
		(after.CPU+after.ChildCPU-before.CPU-before.ChildCPU)*1000/n, (after.ChildCPU-before.ChildCPU)*1000/n,
		float64(after.Allocs-before.Allocs)/n, float64(after.AllocBytes-before.AllocBytes)/n/1024,
		max(0, after.LockWait-before.LockWait)*1000/n, float64(after.Writes-before.Writes)/n,
		usedConns, mb(float64(peak)), (float64(busy.HeapLive+busy.Stacks)-float64(idle.HeapLive+idle.Stacks))/float64(turns)/1024,
		threads, busy.Goroutines, end.Goroutines, files, endFiles, mb(float64(before.HeapLive)), mb(float64(end.HeapLive)))
	if *flagSettle {
		time.Sleep(95 * time.Second)
		left := d.stats(true)
		fmt.Printf("  95 s later: %d goroutines (%d before), %d files, %s live\n", left.Goroutines, before.Goroutines, d.files(), mb(float64(left.HeapLive)))
	}
	if m.lists.Load() > 1 {
		fmt.Printf("  model lists asked for: %d\n", m.lists.Load())
	}
	if got := float64(after.Allocs-before.Allocs) / n; *flagMaxAlloc > 0 && got > float64(*flagMaxAlloc) {
		t.Errorf("a turn allocates %.0f times, more than %d; %s", got, *flagMaxAlloc, d.allocators())
	}
	if got := float64(after.Written-before.Written) / n / 1024; *flagMaxBytes > 0 && got > float64(*flagMaxBytes) {
		t.Errorf("the daemon writes %.0f kB for a turn, more than %d", got, *flagMaxBytes)
	}
	if *flagMaxAdded > 0 && w95 > *flagMaxAdded {
		t.Errorf("p95 of what is added to a turn is %s, more than %s", w95, *flagMaxAdded)
	}
}
