package tui

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

func liveEv(typ, id string, data map[string]any) *core.Event {
	if data == nil {
		data = map[string]any{}
	}
	data["tool_call_id"] = id
	return &core.Event{Type: typ, Data: data}
}

func liveTail(id string, n int, tail string) *core.Event {
	return liveEv("tool.output", id, map[string]any{"tail": tail, "total_bytes": float64(n)})
}

func liveStart(id, command string) *core.Event {
	return liveEv("tool.start", id, map[string]any{"tool": "bash", "command": command})
}

func testLiveTasks(buf *bytes.Buffer, share time.Duration) (*LiveTasks, func(string) *liveTask) {
	t := NewLiveTasks(context.Background(), nil, buf)
	t.share = share
	return t, func(label string) *liveTask {
		return &liveTask{t: t, label: label, calls: map[string]*liveTaskCall{}}
	}
}

// Every line names its task; the command too while another one of the task
// runs. Equal call ids of two tasks are two calls.
func TestLiveTasksLabels(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	_, task := testLiveTasks(&buf, 0)
	a, b := task("implement 1/2"), task("implement 1/2 · tests")
	a.see(liveStart("c1", "go build\n ./...\x1b[31m"))
	a.see(liveTail("c1", 1, "one"))
	b.see(liveStart("c1", "go test"))
	b.see(liveTail("c1", 1, "two\nthree"))
	a.see(liveStart("c2", "go vet"))
	a.see(liveTail("c2", 1, "four"))
	a.see(liveTail("c1", 2, "one\nfive"))
	a.see(liveEv("tool.end", "c2", nil))
	a.see(liveTail("c1", 3, "one\nfive\nsix"))
	want := `  ⎿ [implement 1/2] one
  ⎿ [implement 1/2 · tests] two
  ⎿ [implement 1/2 · tests] three
  ⎿ [implement 1/2 · #2 go vet] four
  ⎿ [implement 1/2 · #1 go build ./...] five
  ⎿ [implement 1/2] six
`
	if buf.String() != want {
		t.Fatalf("got\n%swant\n%s", buf.String(), want)
	}
}

// While another command prints too, a noisy one gets one turn per share: its
// newest lines, "…" for the rest, and its last ones when it ends. Alone it
// shows everything.
func TestLiveTasksNoisyOne(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	lt, task := testLiveTasks(&buf, time.Hour)
	noisy, calm := task("noisy"), task("calm")
	noisy.see(liveTail("n", 1, "alone 1"))
	noisy.see(liveTail("n", 2, "alone 1\nalone 2"))
	calm.see(liveTail("c", 1, "hello"))
	for i := 0; i < 1000; i++ {
		noisy.see(liveTail("n", 10+i, fmt.Sprintf("a %d\nb %d", i, i)))
	}
	noisy.see(liveEv("tool.end", "n", nil))
	calm.see(liveTail("c", 2, "hello\nworld")) // alone again: at once
	got := strings.ReplaceAll(strings.TrimSpace(strings.ReplaceAll(buf.String(), "  ⎿ ", "")), "\n", "|")
	want := "[noisy] alone 1|[noisy] alone 2|[calm] hello|[noisy] …|[noisy] a 999|[noisy] b 999|[calm] world"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if lt.talking != 1 {
		t.Fatalf("talking %d", lt.talking)
	}
}

// What was held back is printed by itself when the command says no more.
func TestLiveTasksHeldBackIsPrinted(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	lt, task := testLiveTasks(&buf, 20*time.Millisecond)
	a, b := task("a"), task("b")
	a.see(liveTail("c", 1, "a1"))
	b.see(liveTail("c", 1, "b1"))
	b.see(liveTail("c", 2, "b1\nb2"))
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		lt.mu.Lock()
		got := buf.String()
		lt.mu.Unlock()
		if strings.HasSuffix(got, "[b] b2\n") {
			return
		}
	}
	t.Fatalf("got %q", buf.String())
}

// A followed task brings its subagents, each once and under its own name;
// parallel writers never mix within a line, and nothing comes after Close.
func TestLiveTasksFollowsSubagents(t *testing.T) {
	t.Parallel()
	const lines = 50
	mux := http.NewServeMux()
	stream := func(id string, evs ...string) {
		mux.HandleFunc("/v1/tasks/"+id+"/events/stream", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			for i, ev := range evs {
				fmt.Fprintf(w, "id: %d\ndata: {\"seq\":%d,%s}\n\n", i+1, i+1, ev)
			}
			w.(http.Flusher).Flush()
			if id == "tsk_bg" { // a background subagent goes on
				<-r.Context().Done()
			}
		})
	}
	sub := func(id string) string {
		return `"type":"subagent.started","data":{"child_task_id":"` + id + `","agent_name":"helper","description":"run tests"}`
	}
	var out []string
	for i := 1; i <= lines; i++ {
		out = append(out, fmt.Sprintf(`"type":"tool.output","data":{"tool_call_id":"c","tail":"line %d\nline %d","total_bytes":%d}`, i-1, i, i))
	}
	out = append(out, `"type":"tool.end","data":{"tool_call_id":"c"}`, `"type":"task.completed","data":{}`)
	stream("tsk_p", sub("tsk_a"), sub("tsk_b"), sub("tsk_a"), sub("tsk_bg"), `"type":"task.completed","data":{}`)
	stream("tsk_a", out...)
	stream("tsk_b", out...)
	stream("tsk_bg", `"type":"tool.output","data":{"tool_call_id":"c","tail":"still here","total_bytes":1}`)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	var buf bytes.Buffer
	lt := NewLiveTasks(t.Context(), client.New(srv.URL), &buf)
	lt.share = 0
	lt.Follow("tsk_p", "verify 1/1")
	lt.Follow("tsk_p", "verify 1/1")
	lt.Close(2 * time.Second)
	got := buf.String()
	lt.Follow("tsk_a", "late")
	whole := regexp.MustCompile(`^  ⎿ \[verify 1/1 · run tests( \(\d\))?\] (line \d+|…|still here)$`)
	count := map[string]int{}
	for _, line := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		m := whole.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("line %q", line)
		}
		count[m[1]]++
	}
	if len(count) != 3 || count[""] < lines || count[" (2)"] < lines || count[" (3)"] != 1 {
		t.Fatalf("lines per subagent %v\n%s", count, got)
	}
	if buf.String() != got {
		t.Fatal("written after Close")
	}
}
