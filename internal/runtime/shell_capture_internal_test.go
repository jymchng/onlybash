package runtime

import (
	"bytes"
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// PRD-046 S46-2: the ring keeps exactly the newest shellLogLimit bytes for
// random write sizes, and ReadFrom follows it by offset (PRD-048).
func TestShellLogRingMatchesNaive(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2))
	l := &shellLog{}
	var all []byte
	var offset int64
	var followed []byte
	for i := 0; i < 400; i++ {
		n := r.IntN(64 << 10)
		if i%97 == 0 {
			n = shellLogLimit + r.IntN(1000)
		}
		p := make([]byte, n)
		for j := range p {
			p[j] = byte(r.IntN(256))
		}
		all = append(all, p...)
		_, _ = l.Write(p)
		want := all
		if len(want) > shellLogLimit {
			want = want[len(want)-shellLogLimit:]
		}
		got, trunc := l.String()
		if got != string(want) || trunc != (len(all) > shellLogLimit) {
			t.Fatalf("write %d: window differs (len %d vs %d)", i, len(got), len(want))
		}
		if i%5 == 0 {
			data, next, gap := l.ReadFrom(offset, 0)
			if gap {
				followed = followed[:0]
				followed = append(followed, data...)
			} else {
				followed = append(followed, data...)
			}
			offset = next
			if offset != int64(len(all)) || !bytes.HasSuffix(all, followed[max(0, len(followed)-len(data)):]) {
				t.Fatalf("follow: offset %d of %d", offset, len(all))
			}
		}
	}
	if data, next, gap := l.ReadFrom(int64(len(all))-10, 4); string(data) != string(all[len(all)-10:len(all)-6]) || next != int64(len(all))-6 || gap {
		t.Fatalf("bounded read: %q %d %v", data, next, gap)
	}
	if _, _, gap := l.ReadFrom(0, 1); !gap {
		t.Fatal("expected a gap for an overwritten offset")
	}
}

// PRD-046 S46-1: 10 MiB in 4 KiB writes costs O(bytes). Before: 9.1 s and
// 5.46 GB allocated (evidence/169).
func BenchmarkShellLog10MiB4K(b *testing.B) {
	chunk := make([]byte, 4096)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l := &shellLog{}
		for j := 0; j < 2560; j++ {
			_, _ = l.Write(chunk)
		}
	}
}

func TestShellLogCostGate(t *testing.T) {
	if testing.Short() {
		t.Skip("benchmark gate")
	}
	res := testing.Benchmark(BenchmarkShellLog10MiB4K)
	if per := res.AllocedBytesPerOp(); per > 4<<20 {
		t.Fatalf("allocated %d B/op, gate 4 MiB", per)
	}
}

// S46-3 (result side): long output keeps its start and end, says what was
// dropped and where the rest is.
func TestTruncateOutputHeadAndTail(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	for i := 1; i <= 20000; i++ {
		b.WriteString(strconv.Itoa(i) + "\n")
	}
	out, omitted := truncateOutputAt(b.String(), 4096, "stdout", "/x/sh_1.log")
	if !strings.HasPrefix(out, "1\n2\n") || !strings.HasSuffix(out, "19999\n20000\n") {
		t.Fatalf("head/tail missing:\n%s", out[:80])
	}
	if omitted <= 0 || !strings.Contains(out, "the complete output is in /x/sh_1.log") {
		t.Fatalf("hint: %d %q", omitted, out)
	}
	if len(out) > 4096+300 {
		t.Fatalf("result %d bytes", len(out))
	}
	if s, n := truncateOutputAt("short", 4096, "stdout", ""); s != "short" || n != 0 {
		t.Fatal("short output changed")
	}
	// UTF-8 is never split.
	s, _ := truncateOutputAt(strings.Repeat("é", 5000), 1001, "stdout", "")
	if !strings.HasPrefix(s, "é") || strings.ContainsRune(s, '\uFFFD') {
		t.Fatalf("utf-8 split")
	}
}

// S46-4/S46-5: a real command printing 200,000 lines through the shell
// registry: the result has both ends and points at a file with every line;
// a small command makes no file.
func TestBashSpillsCompleteOutput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ex := sandbox.NewLocal(sandbox.Policy{Workspace: dir})
	t.Cleanup(func() { _ = ex.Close() })
	shells := NewShells()
	spill := filepath.Join(dir, "tool-output")
	e := NewEngine(Options{})
	cfg := &Config{Shells: shells, Executor: ex}
	res := e.runShell(context.Background(), cfg, sandbox.ExecRequest{Command: "seq 1 200000", Dir: dir, MaxOutput: 64 << 10}, "", false, 30*time.Second, spill)
	stdout, _ := res.Data["stdout"].(string)
	path, _ := res.Data["output_path"].(string)
	if !strings.HasPrefix(stdout, "1\n") || !strings.HasSuffix(strings.TrimSpace(stdout), "200000") {
		t.Fatalf("result: %v", res.Data)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("spill %q: %v", path, err)
	}
	if lines := strings.Count(string(data), "\n"); lines != 200000 {
		t.Fatalf("spill has %d lines", lines)
	}
	small := e.runShell(context.Background(), cfg, sandbox.ExecRequest{Command: "echo hi", Dir: dir}, "", false, 30*time.Second, spill)
	if _, ok := small.Data["output_path"]; ok {
		t.Fatalf("small output spilled: %v", small.Data)
	}
}

// S46-6: the read tool opens spill files outside the workspace; write does
// not, and other paths beside them stay closed.
func TestReadToolOpensSpillFiles(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	work := t.TempDir()
	ws := &Workspace{Root: work, Workspace: work, Memory: filepath.Join(state, "memory"), Artifact: filepath.Join(state, "artifact")}
	spill := filepath.Join(toolOutputDir(ws), "sh_1.log")
	_ = os.MkdirAll(filepath.Dir(spill), 0o700)
	_ = os.WriteFile(spill, []byte("line one\nline two\n"), 0o600)
	_ = os.MkdirAll(ws.Memory, 0o700)
	_ = os.WriteFile(filepath.Join(ws.Memory, "secret.txt"), []byte("no"), 0o600)
	e := NewEngine(Options{FileTools: true})
	cfg := &Config{}
	read := e.readTool(cfg, ws)
	out := read.exec(context.Background(), []byte(`{"path":`+strconv.Quote(spill)+`}`))
	if out.IsError || !strings.Contains(out.encode(), "line two") {
		t.Fatalf("read spill: %s", out.encode())
	}
	if bad := read.exec(context.Background(), []byte(`{"path":`+strconv.Quote(filepath.Join(ws.Memory, "secret.txt"))+`}`)); !bad.IsError {
		t.Fatalf("read outside the spill dir succeeded: %s", bad.encode())
	}
	write := e.writeTool(cfg, ws)
	if w := write.exec(context.Background(), []byte(`{"path":`+strconv.Quote(spill)+`,"content":"x"}`)); !w.IsError {
		t.Fatalf("write to the spill file succeeded")
	}
}

// PRD-048 S48-2/S48-3: a command that prints over time sends tool.output
// events with its newest lines, at most every liveOutputEvery; a silent one
// sends none.
func TestLiveOutputEvents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ex := sandbox.NewLocal(sandbox.Policy{Workspace: dir})
	t.Cleanup(func() { _ = ex.Close() })
	var mu sync.Mutex
	var tails []string
	cfg := &Config{Shells: NewShells(), Executor: ex, Events: func(ev core.Event) {
		if ev.Type == "tool.output" {
			mu.Lock()
			tails = append(tails, ev.Data["tail"].(string))
			mu.Unlock()
		}
	}}
	e := NewEngine(Options{})
	start := time.Now()
	e.runShell(context.Background(), cfg, sandbox.ExecRequest{Command: "for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do echo line $i; sleep 0.05; done", Dir: dir}, "", false, 30*time.Second, "")
	took := time.Since(start)
	mu.Lock()
	n, last := len(tails), ""
	if n > 0 {
		last = tails[n-1]
	}
	mu.Unlock()
	if n < 2 || n > int(took/liveOutputEvery)+1 {
		t.Fatalf("%d events over %s", n, took)
	}
	if !strings.Contains(last, "line 1") || strings.Count(last, "\n") > liveTailLines-1 {
		t.Fatalf("last tail %q", last)
	}
	tails = nil
	e.runShell(context.Background(), cfg, sandbox.ExecRequest{Command: "sleep 0.6", Dir: dir}, "", false, 30*time.Second, "")
	if len(tails) != 0 {
		t.Fatalf("silent command sent %d events", len(tails))
	}
}

// S48-7: progress bars drawn with \r collapse to their final state; escape
// sequences are removed; only the newest lines are kept.
func TestLiveTail(t *testing.T) {
	t.Parallel()
	got := liveTail("\x1b[32mok\x1b[0m\n10%\r50%\r100%\ndone\n")
	if got != "ok\n100%\ndone" {
		t.Fatalf("%q", got)
	}
	var b strings.Builder
	for i := 0; i < 30; i++ {
		b.WriteString("row " + strconv.Itoa(i) + "\n")
	}
	if got := liveTail(b.String()); strings.Count(got, "\n") != liveTailLines-1 || !strings.HasSuffix(got, "row 29") {
		t.Fatalf("%q", got)
	}
}

// S48-4 (registry side): ReadOutput returns only new bytes and the next
// offset; the full read is unchanged.
func TestShellsReadOutput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ex := sandbox.NewLocal(sandbox.Policy{Workspace: dir})
	t.Cleanup(func() { _ = ex.Close() })
	r := NewShells()
	sh := r.start("ses", "tsk", "", "", ex, sandbox.ExecRequest{Command: "printf 'abc'; sleep 0.2; printf 'def'", Dir: dir}, true, "", 0)
	<-sh.done
	info, ok := r.ReadOutput(sh.info.ID, 3, 0)
	if !ok || info.Output != "def" || info.NextOffset == nil || *info.NextOffset != 6 || info.Gap {
		t.Fatalf("read from 3: %+v", info)
	}
	if full, _ := r.Get(sh.info.ID); full.Output != "abcdef" || full.OutputBytes != 6 {
		t.Fatalf("full: %+v", full)
	}
}

// Card #129: what a command printed since the last tick is sent once when it
// ends, and nothing is sent when there is nothing new to see. A quick
// command costs at most one event of a bounded size.
func TestLiveOutputAtEnd(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ex := sandbox.NewLocal(sandbox.Policy{Workspace: dir})
	t.Cleanup(func() { _ = ex.Close() })
	// A command goes on once its first line was sent, however long that takes.
	const wait = "while [ ! -e sent ]; do sleep 0.05; done; "
	for _, tc := range []struct {
		name, command string
		timeout       time.Duration
		want          []string // the tails sent
	}{
		{"quick failure", "printf 'out\\nbad\\n' >&2; exit 2", 30 * time.Second, []string{"out\nbad"}},
		{"last lines", "echo first; " + wait + "echo last; exit 1", 30 * time.Second, []string{"first", "first\nlast"}},
		{"nothing new", "echo first; " + wait, 30 * time.Second, []string{"first"}},
		{"only a newline new", "printf first; " + wait + "echo", 30 * time.Second, []string{"first"}},
		{"silent", "true", 30 * time.Second, nil},
		{"blank", "echo; echo", 30 * time.Second, nil},
		{"timed out", "echo first; sleep 30", 3 * time.Second, []string{"first"}},
	} {
		var tails []string
		sent := filepath.Join(dir, "sent")
		_ = os.Remove(sent)
		cfg := &Config{Shells: NewShells(), Executor: ex, Events: func(ev core.Event) {
			if ev.Type == "tool.output" {
				_ = os.WriteFile(sent, nil, 0o600)
				tails = append(tails, ev.Data["tail"].(string))
			}
		}}
		NewEngine(Options{}).runShell(context.Background(), cfg, sandbox.ExecRequest{Command: tc.command, Dir: dir}, "", false, tc.timeout, "")
		if strings.Join(tails, "|") != strings.Join(tc.want, "|") {
			t.Errorf("%s: sent %q, want %q", tc.name, tails, tc.want)
		}
	}
	var tails []string
	cfg := &Config{Shells: NewShells(), Executor: ex, Events: func(ev core.Event) { tails = append(tails, ev.Data["tail"].(string)) }}
	began := time.Now()
	NewEngine(Options{}).runShell(context.Background(), cfg, sandbox.ExecRequest{Command: "head -c 200000 /dev/zero | tr '\\0' 'x' | fold -w 200; echo end", Dir: dir}, "", false, 30*time.Second, "")
	// One at its end, and one for each tick that a slow machine needs for it.
	if most := 1 + int(time.Since(began)/liveOutputEvery); len(tails) == 0 || len(tails) > most || !strings.HasSuffix(tails[len(tails)-1], "end") {
		t.Errorf("burst sent %d times, at most %d expected: %q", len(tails), most, tails)
	}
	for _, tail := range tails {
		if len(tail) > 2*liveTailBytes {
			t.Errorf("burst sent %d bytes at once", len(tail))
		}
	}
}

// printer is an executor whose commands print n bytes.
type printer struct {
	sandbox.Executor
	n int
}

func (p printer) Exec(_ context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	_, _ = req.Output.Write(make([]byte, p.n))
	return &sandbox.ExecResult{Stdout: strings.Repeat("x", 64<<10)}, nil
}

// Each finished foreground command kept its log, up to 1 MiB, for an hour
// although its turn had the result: a day of builds and tests filled the
// daemon's memory (card #236).
func TestFinishedCommandsLeaveNoLog(t *testing.T) {
	const commands = 32
	cfg := &Config{Shells: NewShells(), Session: &core.Session{ID: "ses"}, Task: &core.Task{ID: "tsk"},
		Executor: printer{n: shellLogLimit}}
	e := NewEngine(Options{})
	for range commands {
		if r := e.runShell(context.Background(), cfg, sandbox.ExecRequest{Command: "build"}, "", false, 30*time.Second, ""); r.Data["exit_code"] != 0 {
			t.Fatalf("result %v", r.Data)
		}
	}
	held := 0
	cfg.Shells.mu.Lock()
	for _, sh := range cfg.Shells.shells {
		held += cap(sh.log.ring) + len(sh.result.Stdout)
	}
	cfg.Shells.mu.Unlock()
	if left := cfg.Shells.List("ses"); len(left) != 0 || held != 0 {
		t.Errorf("%d commands ended: %d still listed, holding %d bytes", commands, len(left), held)
	}

	// A background one stays readable.
	e.runShell(context.Background(), cfg, sandbox.ExecRequest{Command: "serve"}, "", true, 30*time.Second, "")
	id := cfg.Shells.List("ses")[0].ID
	cfg.Shells.wait(context.Background(), id, 30*time.Second)
	if info, ok := cfg.Shells.Get(id); !ok || len(info.Output) != shellLogLimit {
		t.Errorf("the background shell's output: %v, %d bytes", ok, len(info.Output))
	}
}

// Commands that end within one tick of the clock are told of in the order
// they ended, not in a random one (card #411; seen on Windows).
func TestNoticesKeepTheOrderOfTheEnds(t *testing.T) {
	t.Parallel()
	at := time.Now()
	for range 20 {
		r := NewShells()
		var want []string
		for i := range int64(6) {
			name := string(rune('a' + i))
			r.shells[name] = &shell{endedNo: i, info: ShellInfo{ID: name, SessionID: "ses", Description: "job " + name, State: ShellCompleted, EndedAt: &at}}
			want = append(want, "job "+name)
		}
		for i, text := range r.TakeNotices("ses") {
			if !strings.Contains(text, want[i]) {
				t.Fatalf("notice %d is not of %q: %s", i, want[i], text)
			}
		}
	}
}

// lateStop is a turn's context that ends after some looks at it.
type lateStop struct {
	context.Context
	looks atomic.Int32
}

func (c *lateStop) Err() error {
	if c.looks.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

// waitingExec runs a command until it is stopped.
type waitingExec struct{ sandbox.Executor }

func (waitingExec) Exec(ctx context.Context, _ sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	<-ctx.Done()
	return &sandbox.ExecResult{}, ctx.Err()
}

// A background command does not outlive a turn that was stopped just before
// or while it started (card #411; seen on macOS).
func TestBackgroundCommandOfAStoppedTurn(t *testing.T) {
	t.Parallel()
	for looks := range int32(2) {
		r := NewShells()
		t.Cleanup(r.Close)
		ctx := &lateStop{Context: context.Background()}
		ctx.looks.Store(looks)
		cfg := &Config{Session: &core.Session{ID: "ses"}, Executor: waitingExec{}, Shells: r}
		res := new(EngineImpl).runShell(ctx, cfg, sandbox.ExecRequest{Command: "server"}, "", true, time.Second, "")
		if !res.IsError || r.Running("ses") != 0 || len(r.TakeNotices("ses")) != 0 {
			t.Errorf("stopped after %d looks: %+v, %d still run", looks, res, r.Running("ses"))
		}
	}
}
