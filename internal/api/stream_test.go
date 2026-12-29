package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/store"
)

// sseFrame is one dispatched SSE event: its id line and data payload.
type sseFrame struct {
	id   string
	data string
}

// frameEvent decodes a frame's data as a task event.
func frameEvent(t *testing.T, f sseFrame) core.Event {
	t.Helper()
	var ev core.Event
	if err := json.Unmarshal([]byte(f.data), &ev); err != nil {
		t.Fatalf("frame %q: %v", f.data, err)
	}
	return ev
}

// readFrames reads SSE frames until limit data frames (0 = until EOF).
func readFrames(t *testing.T, r io.Reader, limit int) []sseFrame {
	t.Helper()
	sc := bufio.NewScanner(r)
	var frames []sseFrame
	var cur sseFrame
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if cur.data != "" {
				frames = append(frames, cur)
				cur = sseFrame{}
				if limit > 0 && len(frames) == limit {
					return frames
				}
			}
		case strings.HasPrefix(line, "id: "):
			cur.id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "data: "):
			cur.data = strings.TrimPrefix(line, "data: ")
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("read stream: %v", err)
	}
	return frames
}

// openStream GETs an SSE endpoint and returns the live response. The body is
// closed when the test ends.
func openStream(t *testing.T, url string, header map[string]string) *http.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("stream status %d", resp.StatusCode)
	}
	return resp
}

// seedEvents creates a task in state and appends n events (sequences 1..n).
func seedEvents(t *testing.T, mem *store.Memory, taskID string, state core.TaskState, n int) {
	t.Helper()
	ctx := context.Background()
	if err := mem.CreateTask(ctx, &core.Task{ID: taskID, State: state, Input: "x", CreatedAt: core.Now(), Version: 1}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		if err := mem.AppendEvent(ctx, &core.Event{TaskID: taskID, Type: "note", Data: map[string]any{"n": i}, At: core.Now()}); err != nil {
			t.Fatal(err)
		}
	}
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// S28-1: reconnecting with after_seq=N delivers only events > N, and the
// concatenation of both reads has every event exactly once.
func TestStreamResumeKeepsEveryEventOnce(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	seedEvents(t, mem, "tsk_resume", core.TaskRunning, 6)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	base := ts.URL + "/v1/tasks/tsk_resume/events/stream"

	first := readFrames(t, openStream(t, base, nil).Body, 2)
	after := frameEvent(t, first[len(first)-1]).Seq
	second := readFrames(t, openStream(t, fmt.Sprintf("%s?after_seq=%d", base, after), nil).Body, 4)

	seen := map[int64]int{}
	for _, f := range append(first, second...) {
		seen[frameEvent(t, f).Seq]++
	}
	if len(seen) != 6 {
		t.Fatalf("delivered %d distinct events, want 6: %v", len(seen), seen)
	}
	for seq := int64(1); seq <= 6; seq++ {
		if seen[seq] != 1 {
			t.Fatalf("seq %d delivered %d times; all: %v", seq, seen[seq], seen)
		}
	}
}

// S28-2: Last-Event-ID is honoured when after_seq is absent; the query wins
// when both are set.
func TestStreamCursorHeaderAndQuery(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	seedEvents(t, mem, "tsk_cursor", core.TaskCompleted, 4)
	if err := mem.AppendEvent(context.Background(), &core.Event{TaskID: "tsk_cursor", Type: "task.completed"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	base := ts.URL + "/v1/tasks/tsk_cursor/events/stream"

	cases := []struct {
		name   string
		query  string
		header string
		want   string
	}{
		{"header", "", "3", "[4 5]"},
		{"query wins", "?after_seq=1", "3", "[2 3 4 5]"},
		{"query zero wins", "?after_seq=0", "3", "[1 2 3 4 5]"},
		{"bad header is ignored", "", "not-a-number", "[1 2 3 4 5]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			header := map[string]string{}
			if tc.header != "" {
				header["Last-Event-ID"] = tc.header
			}
			frames := readFrames(t, openStream(t, base+tc.query, header).Body, 0)
			var got []int64
			for _, f := range frames {
				got = append(got, frameEvent(t, f).Seq)
			}
			if fmt.Sprint(got) != tc.want {
				t.Fatalf("sequences %v, want %s", got, tc.want)
			}
		})
	}
}

// S28-3: frames carry id: <seq> and the stream opens with retry:.
func TestStreamFramesCarryIDAndRetry(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	seedEvents(t, mem, "tsk_ids", core.TaskCompleted, 3)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	body, err := io.ReadAll(openStream(t, ts.URL+"/v1/tasks/tsk_ids/events/stream", nil).Body)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	if lines[0] != "retry: 1000" {
		t.Fatalf("stream does not open with retry: %q", lines[0])
	}
	frames := 0
	for i, line := range lines {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		frames++
		var ev core.Event
		if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev); err != nil {
			t.Fatalf("frame %q: %v", line, err)
		}
		if i == 0 || lines[i-1] != fmt.Sprintf("id: %d", ev.Seq) {
			t.Fatalf("frame %d has no matching id line: %q", ev.Seq, line)
		}
	}
	if frames != 4 { // the three, and how the task ended
		t.Fatalf("got %d data frames, want 4:\n%s", frames, body)
	}
}

// gapStore simulates a retention-bounded store: a cursor below oldest is
// answered with one synthetic events.gap first, as Memory does after pruning
// stream frames (PRD-029).
type gapStore struct {
	*store.Memory
	oldest int64
}

func (g *gapStore) ListEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error) {
	evs, err := g.Memory.ListEvents(ctx, taskID, afterSeq, limit)
	if err != nil || afterSeq >= g.oldest {
		return evs, err
	}
	out := []*core.Event{{
		TaskID: taskID,
		Seq:    g.oldest,
		Type:   "events.gap",
		Data:   map[string]any{"requested_after": afterSeq, "oldest_seq": g.oldest},
		At:     core.Now(),
	}}
	for _, ev := range evs {
		if ev.Seq >= g.oldest {
			out = append(out, ev)
		}
	}
	return out, nil
}

// S28-4: events.gap is the first event when the cursor is below the retained
// window.
func TestStreamSignalsGapBelowRetainedWindow(t *testing.T) {
	t.Parallel()
	mem := store.NewMemory()
	gs := &gapStore{Memory: mem, oldest: 3}
	srv := New(Deps{Store: gs})
	seedEvents(t, mem, "tsk_gap", core.TaskCompleted, 5)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)

	frames := readFrames(t, openStream(t, ts.URL+"/v1/tasks/tsk_gap/events/stream?after_seq=0", nil).Body, 0)
	if len(frames) == 0 {
		t.Fatal("no frames")
	}
	gap := frameEvent(t, frames[0])
	if gap.Type != "events.gap" {
		t.Fatalf("first event is %q, want events.gap", gap.Type)
	}
	if gap.Data["requested_after"] != float64(0) || gap.Data["oldest_seq"] != float64(3) {
		t.Fatalf("gap data: %+v", gap.Data)
	}
	if frames[0].id != "3" {
		t.Fatalf("gap id %q, want the oldest sequence 3", frames[0].id)
	}
	for _, f := range frames[1:] {
		if ev := frameEvent(t, f); ev.Seq < 3 {
			t.Fatalf("event %d below the retained window was sent after the gap", ev.Seq)
		}
	}
}

// waitStore counts bounded waits and task reads so the test can prove the
// stream does not spawn a goroutine per wait or re-read the task on every one.
type waitStore struct {
	*store.Memory
	waits       atomic.Int64
	inFlight    atomic.Int64
	maxInFlight atomic.Int64
	gets        atomic.Int64
}

func (s *waitStore) WaitEvents(ctx context.Context, taskID string, afterSeq int64, limit int) ([]*core.Event, error) {
	s.waits.Add(1)
	n := s.inFlight.Add(1)
	defer s.inFlight.Add(-1)
	for {
		old := s.maxInFlight.Load()
		if n <= old || s.maxInFlight.CompareAndSwap(old, n) {
			break
		}
	}
	return s.Memory.WaitEvents(ctx, taskID, afterSeq, limit)
}

func (s *waitStore) GetTask(ctx context.Context, id string) (*core.Task, error) {
	s.gets.Add(1)
	return s.Memory.GetTask(ctx, id)
}

// Each piece of an answer goes out without a look at the task's state, and the
// end still ends the stream at once.
func TestStreamAsksForTheTaskAtItsEnd(t *testing.T) {
	mem := store.NewMemory()
	ws := &waitStore{Memory: mem}
	seedEvents(t, mem, "tsk_many", core.TaskRunning, 0)
	ts := httptest.NewServer(New(Deps{Store: ws}).Handler())
	t.Cleanup(ts.Close)
	sc := bufio.NewScanner(openStream(t, ts.URL+"/v1/tasks/tsk_many/events/stream", nil).Body)
	read := func(what string) {
		t.Helper()
		for sc.Scan() {
			if strings.Contains(sc.Text(), what) {
				return
			}
		}
		t.Fatalf("no %s: %v", what, sc.Err())
	}
	add := func(typ string) {
		t.Helper()
		if err := mem.AppendEvent(t.Context(), &core.Event{TaskID: "tsk_many", Type: typ, At: core.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	for range 100 {
		add("model.delta")
		read("model.delta")
	}
	if n := ws.gets.Load(); n > 2+int64(time.Since(start)/sseTaskRefreshInterval) {
		t.Errorf("the task was read %d times for 100 pieces", n)
	}
	task, err := mem.GetTask(t.Context(), "tsk_many")
	if err != nil {
		t.Fatal(err)
	}
	now := core.Now()
	task.State, task.FinishedAt = core.TaskCompleted, &now
	if err := mem.UpdateTask(t.Context(), task, task.Version); err != nil {
		t.Fatal(err)
	}
	add("task.completed")
	read("task.completed")
	if at := time.Now(); sc.Scan() && sc.Scan() || time.Since(at) > time.Second {
		t.Errorf("the stream goes on: %q", sc.Text())
	}
}

// S28-5: a ping is written while no event arrives, and 100 waits neither grow
// the goroutine count nor overlap.
func TestStreamPingsAndWaitsWithoutGoroutines(t *testing.T) {
	// Not parallel: it shortens the stream timing knobs.
	oldWait, oldPing, oldRefresh := sseWaitInterval, ssePingInterval, sseTaskRefreshInterval
	sseWaitInterval, ssePingInterval, sseTaskRefreshInterval = 5*time.Millisecond, 10*time.Millisecond, 50*time.Millisecond
	defer func() {
		sseWaitInterval, ssePingInterval, sseTaskRefreshInterval = oldWait, oldPing, oldRefresh
	}()

	mem := store.NewMemory()
	ws := &waitStore{Memory: mem}
	srv := New(Deps{Store: ws})
	seedEvents(t, mem, "tsk_wait", core.TaskRunning, 0)
	// The wrapper signals when the stream handler has returned, so the
	// timing knobs can be restored without racing its reads.
	handler := srv.Handler()
	handlerDone := make(chan struct{})
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(handlerDone)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)

	opened := time.Now()
	resp := openStream(t, ts.URL+"/v1/tasks/tsk_wait/events/stream", nil)
	lines := make(chan string, 1024)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()

	// The first ping proves the same goroutine keeps writing while waiting.
	pinged := false
	for !pinged {
		select {
		case line, ok := <-lines:
			if !ok {
				t.Fatal("stream closed before a ping")
			}
			pinged = line == ": ping"
		case <-time.After(5 * time.Second):
			t.Fatal("no ping while waiting")
		}
	}
	baseline := runtime.NumGoroutine()

	deadline := time.Now().Add(10 * time.Second)
	for ws.waits.Load() < 100 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if waits := ws.waits.Load(); waits < 100 {
		t.Fatalf("only %d waits in 10s", waits)
	}
	if got := ws.maxInFlight.Load(); got > 1 {
		t.Fatalf("%d WaitEvents calls overlapped; a wait still owns a goroutine", got)
	}
	// The task is re-read by the clock, not at every wait: a loaded machine
	// makes the waits longer, so count against the time that passed.
	if gets, most := ws.gets.Load(), int64(time.Since(opened)/sseTaskRefreshInterval)+3; gets > most {
		t.Fatalf("re-read the task %d times across %d waits; want at most %d", gets, ws.waits.Load(), most)
	}

	// Other tests of the package leave a goroutine or two that begin or end
	// when they like. A wait that owns one would leave a hundred.
	if after := runtime.NumGoroutine(); after > baseline+int(ws.waits.Load()/10) {
		t.Fatalf("goroutines grew from %d to %d across %d waits", baseline, after, ws.waits.Load())
	}
	// End the stream and wait for the handler to exit before the deferred
	// restore of the timing knobs it reads.
	_ = resp.Body.Close()
	<-handlerDone
	for range lines {
	}
}

// A resume transfers only the remaining events: the wire cost of reading
// after 900 of 1,000 events stays far below a full replay.
func TestStreamResumeWireCost(t *testing.T) {
	t.Parallel()
	srv, mem := newTestAPI(t)
	ctx := context.Background()
	const taskID = "tsk_wire"
	if err := mem.CreateTask(ctx, &core.Task{ID: taskID, State: core.TaskRunning, Input: "x", CreatedAt: core.Now(), Version: 1}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		if err := mem.AppendEvent(ctx, &core.Event{TaskID: taskID, Type: "note", Data: map[string]any{"text": strings.Repeat("x", 80)}, At: core.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	base := ts.URL + "/v1/tasks/" + taskID + "/events/stream"

	wire := func(url string, want int) int64 {
		resp := openStream(t, url, nil)
		cr := &countingReader{r: resp.Body}
		if frames := readFrames(t, cr, want); len(frames) != want {
			t.Fatalf("read %d of %d frames from %s", len(frames), want, url)
		}
		return cr.n
	}
	full := wire(base, 1000)
	resume := wire(base+"?after_seq=900", 100)
	if resume*100/full > 15 {
		t.Fatalf("resume cost %d bytes vs %d full: %d%% of a replay, want <= 15%%", resume, full, resume*100/full)
	}
}
