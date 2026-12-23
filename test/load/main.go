//go:build load && linux

// Command load measures how many requests per second the real daemon answers,
// on loopback, with a stand-in model and no network.
//
//	go build -tags load -o /tmp/ob ./cmd/onlybash
//	go build -tags load -o /tmp/load ./test/load
//	/tmp/load -bin /tmp/ob                         # about a minute
//	/tmp/load -bin /tmp/ob -base /tmp/ob-before    # two versions, in turns
//	/tmp/load -bin /tmp/ob -ops session -c 100 -profile /tmp/prof
//
// It prints, for each request and number of connections, the rate, the
// latencies and what one request costs the daemon: CPU time, allocations, time
// waited for locks, sleeps and system calls. The rate and the latencies
// depend on what else the machine does; the counted columns hardly do. "empty"
// is a net/http server that only says ok: the ceiling.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	bin      = flag.String("bin", "", "the onlybash to measure, built with -tags load")
	base     = flag.String("base", "", "another one to measure in turns with it")
	conns    = flag.String("c", "1,10,100,1000", "numbers of connections")
	ops      = flag.String("ops", "health,sessions,session,task,events,stream,mix,create,prompt", "requests to measure")
	each     = flag.Duration("d", 1200*time.Millisecond, "how long each is measured")
	rounds   = flag.Int("rounds", 1, "how often; the median is printed")
	procs    = flag.Int("procs", 2, "GOMAXPROCS of the daemon")
	sessions = flag.Int("sessions", 1000, "sessions in the store, each with 100 events; 0 is an empty store")
	watchers = flag.Int("watch", 1000, "idle watching clients for the last part; 0 leaves it out")
	profile  = flag.String("profile", "", "write profiles of every measurement to this folder")
	logLevel = flag.String("log", "warn", "log level of the daemon")
)

func copyBody(w io.Writer, r *http.Request) (int64, error) { return io.Copy(w, r.Body) }

func main() {
	if os.Getenv("ONLYBASH_LOAD_EMPTY") != "" {
		fail(serveEmpty())
	}
	flag.Parse()
	if *bin == "" {
		fail(errors.New("-bin is required"))
	}
	dir, err := os.MkdirTemp("", "onlybash-load-")
	fail(err)
	stop, err := run(dir)
	stop()
	_ = os.RemoveAll(dir)
	fail(err)
}

func fail(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "load:", err)
		os.Exit(1)
	}
}

func run(dir string) (stop func(), err error) {
	var targets []*target
	stop = func() {
		for _, t := range targets {
			t.stop()
		}
	}
	model, err := standIn()
	if err != nil {
		return stop, err
	}
	sub := func(name string) string {
		d := filepath.Join(dir, name)
		_ = os.MkdirAll(d, 0o700)
		return d
	}
	empty, err := startEmpty(sub("empty"), *procs)
	if err != nil {
		return stop, err
	}
	targets = append(targets, empty)
	var daemons []*target
	for _, d := range [][2]string{{"before", *base}, {"now", *bin}} {
		if d[1] == "" {
			continue
		}
		t, err := startDaemon(d[0], d[1], sub(d[0]), *procs, *sessions, model)
		if err != nil {
			return stop, err
		}
		targets = append(targets, t)
		if err := t.prepare(); err != nil {
			return stop, fmt.Errorf("%s: %w", t.name, err)
		}
		daemons = append(daemons, t)
	}
	var counts []int
	for _, c := range strings.Split(*conns, ",") {
		n, err := strconv.Atoi(c)
		if err != nil {
			return stop, err
		}
		counts = append(counts, n)
	}

	fmt.Printf("%d sessions with %d events; the daemon has GOMAXPROCS=%d; %v each, %d rounds\n\n", *sessions, *sessions*tasksPerSession*eventsPerTask, *procs, *each, *rounds)
	var steps []step
	for _, op := range append([]string{"empty"}, strings.Split(*ops, ",")...) {
		for _, n := range counts {
			if op == "empty" {
				steps = append(steps, step{op, n, empty})
				continue
			}
			for _, t := range daemons {
				steps = append(steps, step{op, n, t})
			}
		}
	}
	measure(steps, "")
	if *watchers > 0 {
		fmt.Printf("\nWith %d clients that only watch (half a running task, half every change):\n\n", *watchers)
		if err := watching(daemons); err != nil {
			return stop, err
		}
	}
	fmt.Println()
	for _, t := range daemons {
		now, peak := t.memory()
		fmt.Printf("%s: %d MB, at most %d MB\n", t.name, now, peak)
	}
	return stop, nil
}

// prepare makes what the requests need: something to read in an empty store,
// and one turn that goes on.
func (t *target) prepare() error {
	c := t.client()
	defer c.close()
	if len(t.sessions) == 0 {
		if err := prompt(c, t, &worker{}); err != nil {
			return err
		}
		if err := c.do("GET", "/v1/tasks?limit=1", ""); err != nil {
			return err
		}
		t.sessions, t.tasks = []string{c.field("session_id")}, []string{c.field("task_id")}
	}
	if err := c.do("POST", "/v1/agents/"+t.agent+"/tasks", `{"input":"`+holdPrompt+`"}`); err != nil {
		return err
	}
	t.held = c.field("task_id")
	return nil
}

func (t *target) client() *conn { return &conn{addr: t.addr, token: t.token} }

// worker is one client's state between its requests.
type worker struct {
	session string
	rnd     *rand.Rand
}

// request sends one op and reads its answer to the end.
func request(op string, c *conn, t *target, w *worker) error {
	switch op {
	case "empty":
		return c.do("GET", "/", "")
	case "health":
		return c.do("GET", "/healthz", "")
	case "sessions":
		return c.do("GET", "/v1/sessions?limit=20&order=desc", "")
	case "session":
		return c.do("GET", "/v1/sessions/"+t.sessions[w.rnd.IntN(len(t.sessions))], "")
	case "task":
		return c.do("GET", "/v1/tasks/"+t.tasks[w.rnd.IntN(len(t.tasks))], "")
	case "events": // the last ten of a task
		return c.do("GET", "/v1/tasks/"+t.tasks[w.rnd.IntN(len(t.tasks))]+"/events?after_seq="+strconv.Itoa(eventsPerTask-10), "")
	case "stream": // a finished task's, from its start to its end
		return c.do("GET", "/v1/tasks/"+t.tasks[w.rnd.IntN(len(t.tasks))]+"/events/stream", "")
	case "create":
		return c.do("POST", "/v1/agents/"+t.agent+"/sessions", `{"workspace":"/tmp/project"}`)
	case "prompt":
		return prompt(c, t, w)
	case "mix":
		p := w.rnd.IntN(100)
		for _, m := range []struct {
			share int
			op    string
		}{{30, "session"}, {25, "task"}, {25, "events"}, {5, "sessions"}, {5, "health"}, {5, "stream"}, {4, "create"}, {1, "prompt"}} {
			if p -= m.share; p < 0 {
				return request(m.op, c, t, w)
			}
		}
	}
	return errors.New("no such request: " + op)
}

// prompt sends a prompt to the worker's session and follows the turn to its end.
func prompt(c *conn, t *target, w *worker) error {
	if w.session == "" {
		if err := c.do("POST", "/v1/agents/"+t.agent+"/sessions", `{}`); err != nil {
			return err
		}
		w.session = c.field("session_id")
	}
	if err := c.do("POST", "/v1/agents/"+t.agent+"/tasks", `{"input":"Say something.","session_id":"`+w.session+`"}`); err != nil {
		return err
	}
	if err := c.do("GET", "/v1/tasks/"+c.field("task_id")+"/events/stream", ""); err != nil {
		return err
	}
	if !strings.Contains(string(c.body), `"task.completed"`) {
		return fmt.Errorf("the stream ended without the turn's end: …%s", c.body[max(0, len(c.body)-300):])
	}
	return nil
}

// result is one measurement. The costs are per request.
type result struct {
	rate                                         float64
	p50, p95, p99                                time.Duration
	errs                                         int
	firstErr                                     error
	cpu, wait, allocs, bytes, switches, syscalls float64
}

// step is one thing to measure.
type step struct {
	op string
	n  int
	t  *target
}

// measure takes the steps in turns, as many rounds as asked for, and prints
// the median of each: what else the machine does then hits all of them.
func measure(steps []step, note string) {
	all := make([][]result, len(steps))
	for range *rounds {
		for i, st := range steps {
			start := time.Now()
			r := once(st.op, st.n, st.t)
			all[i] = append(all[i], r)
			fmt.Fprintf(os.Stderr, "%s%s, %d clients, %s: %.0f per second, %.0f µs of CPU (%.0f s)\n", st.op, note, st.n, st.t.name, r.rate, r.cpu, time.Since(start).Seconds())
		}
	}
	header()
	for i, rs := range all {
		row(steps[i].op+note, steps[i].n, steps[i].t.name, median(rs))
	}
}

func median(rs []result) (o result) {
	med := func(f func(*result) float64) float64 {
		v := make([]float64, len(rs))
		for j := range rs {
			v[j] = f(&rs[j])
		}
		slices.Sort(v)
		return max(0, v[len(v)/2])
	}
	dur := func(f func(*result) time.Duration) time.Duration {
		return time.Duration(med(func(r *result) float64 { return float64(f(r)) }))
	}
	o.rate = med(func(r *result) float64 { return r.rate })
	o.p50, o.p95, o.p99 = dur(func(r *result) time.Duration { return r.p50 }), dur(func(r *result) time.Duration { return r.p95 }), dur(func(r *result) time.Duration { return r.p99 })
	o.cpu, o.wait = med(func(r *result) float64 { return r.cpu }), med(func(r *result) float64 { return r.wait })
	o.allocs, o.bytes = med(func(r *result) float64 { return r.allocs }), med(func(r *result) float64 { return r.bytes })
	o.switches, o.syscalls = med(func(r *result) float64 { return r.switches }), med(func(r *result) float64 { return r.syscalls })
	for _, r := range rs {
		o.errs += r.errs
		if o.firstErr == nil {
			o.firstErr = r.firstErr
		}
	}
	return o
}

func once(op string, n int, t *target) (r result) {
	var (
		wg       sync.WaitGroup
		warm     sync.WaitGroup
		phase    atomic.Int32 // 0 warming up, 1 measuring, 2 over
		mu       sync.Mutex
		all      []uint32 // microseconds
		firstErr error
		errs     int
	)
	warm.Add(n)
	for i := range n {
		wg.Go(func() {
			c := t.client()
			defer c.close()
			w := &worker{rnd: rand.New(rand.NewPCG(uint64(i), 290))}
			var took []uint32
			bad, isWarm := 0, false
			var badErr error
			for {
				ph := phase.Load()
				if ph == 2 {
					break
				}
				at := time.Now()
				err := request(op, c, t, w)
				if ph == 1 {
					if err == nil {
						// The clocks of a shared machine's CPUs can differ.
						took = append(took, uint32(max(0, time.Since(at)).Microseconds()))
					} else {
						bad++
					}
				}
				if err != nil {
					badErr = err
					time.Sleep(10 * time.Millisecond)
				}
				if !isWarm {
					isWarm = true
					warm.Done()
				}
			}
			mu.Lock()
			defer mu.Unlock()
			all = append(all, took...)
			errs += bad
			if firstErr == nil {
				firstErr = badErr
			}
		})
	}
	warm.Wait()
	var profiled func() error
	if *profile != "" {
		_ = os.MkdirAll(*profile, 0o755)
		profiled = t.profile(filepath.Join(*profile, fmt.Sprintf("%s-%s-%d", t.name, op, n)))
	}
	before, err := t.counters()
	fail(err)
	phase.Store(1)
	start := time.Now()
	time.Sleep(*each)
	phase.Store(2)
	took := time.Since(start)
	after, err := t.counters()
	fail(err)
	if profiled != nil {
		fail(profiled())
	}
	wg.Wait()
	r.errs, r.firstErr = errs, firstErr
	slices.Sort(all)
	if len(all) == 0 {
		return r
	}
	at := func(q float64) time.Duration {
		return time.Duration(all[min(len(all)-1, int(q*float64(len(all))))]) * time.Microsecond
	}
	k := float64(len(all))
	r.rate, r.p50, r.p95, r.p99 = k/took.Seconds(), at(.5), at(.95), at(.99)
	r.cpu, r.wait = (after.CPU-before.CPU)/k*1e6, (after.LockWait-before.LockWait)/k*1e6
	r.allocs, r.bytes = float64(after.Mallocs-before.Mallocs)/k, float64(after.Bytes-before.Bytes)/k
	r.switches, r.syscalls = float64(after.Switches-before.Switches)/k, float64(after.Syscalls-before.Syscalls)/k
	return r
}

func header() {
	fmt.Println("| request | clients | version | per second | p50 | p95 | p99 | errors | CPU µs | lock wait µs | allocations | bytes | sleeps | reads+writes |")
	fmt.Println("| --- | ---: | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |")
}

func row(op string, n int, name string, r result) {
	ms := func(d time.Duration) string { return strconv.FormatFloat(float64(d.Microseconds())/1000, 'f', 2, 64) }
	fmt.Printf("| %s | %d | %s | %.0f | %s | %s | %s | %d | %.1f | %.1f | %.0f | %.0f | %.2f | %.2f |\n",
		op, n, name, r.rate, ms(r.p50), ms(r.p95), ms(r.p99), r.errs, r.cpu, r.wait, r.allocs, r.bytes, r.switches, r.syscalls)
	if r.firstErr != nil {
		fmt.Printf("\n%s with %d clients, %s: %v\n\n", op, n, name, r.firstErr)
	}
}

// watching measures reads and turns again while many clients only listen.
func watching(daemons []*target) error {
	var steps []step
	for _, op := range []string{"session", "prompt"} {
		for _, t := range daemons {
			steps = append(steps, step{op, 10, t})
		}
	}
	measure(steps, ", nobody watches")
	var got, lost atomic.Int64
	for _, t := range daemons {
		var opened sync.WaitGroup
		for i := range *watchers {
			path := "/v1/events/stream"
			if i%2 == 0 {
				path = "/v1/tasks/" + t.held + "/events/stream"
			}
			opened.Add(1)
			go func() {
				once := sync.OnceFunc(opened.Done)
				err := t.client().watch(path, once, func(n int) { got.Add(int64(n)) })
				if err != nil {
					lost.Add(1)
				}
				once()
			}()
		}
		opened.Wait()
	}
	if lost.Load() > 0 {
		return fmt.Errorf("%d of the watching clients were turned away", lost.Load())
	}
	time.Sleep(500 * time.Millisecond)
	idle := make([]string, len(daemons))
	for i, t := range daemons {
		a, err := t.counters()
		if err != nil {
			return err
		}
		time.Sleep(4 * time.Second)
		b, err := t.counters()
		if err != nil {
			return err
		}
		idle[i] = fmt.Sprintf("%s: while they only wait the daemon uses %.1f%% of a CPU, %.0f allocations and %.0f sleeps a second",
			t.name, (b.CPU-a.CPU)/4*100, float64(b.Mallocs-a.Mallocs)/4, float64(b.Switches-a.Switches)/4)
	}
	fmt.Println()
	measure(steps, ", they watch")
	fmt.Println()
	for _, s := range idle {
		fmt.Println(s)
	}
	fmt.Printf("%d watching clients were cut off\n", lost.Load())
	return nil
}
