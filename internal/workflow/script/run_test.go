package script_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/workflow/script"
	"github.com/jymchng/onlybash/internal/workflow/script/engine"
)

// The test program is also the engine, as onlybash is; and with "liar" an
// engine that breaks the rules.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case script.EngineArg:
			os.Exit(engine.Main(os.Stdin, os.Stdout))
		case "liar":
			liar(os.Args[2])
		}
	}
	os.Exit(m.Run())
}

const head = "export const meta = { name: 'test', description: 'a test' }\n"

// answers is an Agent that answers with its prompt.
func answers(_ context.Context, c script.Call) (json.RawMessage, error) {
	return json.Marshal("did " + c.Prompt)
}

func run(t *testing.T, r script.Runner, body, args string) (string, error) {
	t.Helper()
	if r.Agent == nil {
		r.Agent = answers
	}
	var in json.RawMessage
	if args != "" {
		in = json.RawMessage(args)
	}
	v, err := r.Run(t.Context(), head+body, in)
	return string(v), err
}

func TestScripts(t *testing.T) {
	for _, c := range []struct{ name, body, args, want string }{
		{"returns a value", "return {a: [1, 'x', null]}", "", `{"a":[1,"x",null]}`},
		{"returns nothing", "", "", "null"},
		{"awaits an agent", "const a = await agent('one'); return a + '!'", "", `"did one!"`},
		{"args", "return args.map(n => n + 1)", "[1,2]", "[2,3]"},
		{"no args", "return typeof args", "", `"undefined"`},
		{"meta", "return meta.name", "", `"test"`},
		{"pipeline", "return (await pipeline(['a','b','c'], x => x === 'b' ? null : agent(x))).filter(Boolean)", "", `["did a","did c"]`},
		{"pipeline with steps", "return pipeline(['a'], x => agent(x), (y, x, i) => y + x + i)", "", `["did aa0"]`},
		{"parallel", "return parallel([() => agent('a'), () => 2, agent('b')])", "", `["did a",2,"did b"]`},
		{"a failure in a group is null", "return pipeline([1,2], x => { if (x === 1) throw new Error('no'); return x })", "", "[null,2]"},
		{"a failure alone can be caught", "try { await agent('bad') } catch (e) { return e instanceof Error && e.message }", "", `"it broke"`},
		{"a failure nobody waits for", "agent('bad'); return await agent('x')", "", `"did x"`},
		{"dates with a time", "const d = new Date(0); return [d.toISOString(), d instanceof Date, d.constructor === Date]", "", `["1970-01-01T00:00:00.000Z",true,true]`},
		{"changed built-ins", "JSON.parse = JSON.stringify = Promise.all = () => { throw 1 }; return parallel([() => agent('a')])", "", `["did a"]`},
		{"nothing of the system", "return ['process','require','fetch','setTimeout','console','Deno','Bun','WebAssembly','importScripts','ArrayBuffer','Uint8Array','Float64Array','BigInt64Array','DataView'].filter(n => n in globalThis)", "", "[]"},
		{"no Go objects", "try { await agent('bad') } catch (e) { return [Object.getOwnPropertyNames(e).filter(n => n !== 'stack' && n !== 'message'), Object.getOwnPropertyNames(agent('x'))] }", "", "[[],[]]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := script.Runner{Agent: func(ctx context.Context, call script.Call) (json.RawMessage, error) {
				if call.Prompt == "bad" {
					return nil, errors.New("it broke")
				}
				return answers(ctx, call)
			}}
			if got, err := run(t, r, c.body, c.args); err != nil || got != c.want {
				t.Errorf("%s, %v; want %s", got, err, c.want)
			}
		})
	}
}

func TestScriptErrors(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"syntax", "const a = ;", "line 2: const a = ;"},
		{"import", "const fs = await import('fs')", "cannot load modules"},
		{"throws", "\nthrow new Error('oh')", "Error: oh (line 3)"},
		{"throws a text", "throw 'oh'", "oh"},
		{"throws a trap", "throw { toString() { throw 1 } }", "the script failed"},
		{"unknown name", "require('fs')", "require is not defined"},
		{"waits for nothing", "await new Promise(() => {})", "never happens"},
		{"random", "return Math.random()", "Math.random() is not available"},
		{"now", "return Date.now()", "Date.now() is not available"},
		{"new Date", "return new Date()", "new Date() without a time is not available"},
		{"another way to the time", "return new (Object.getPrototypeOf(new Date(0)).constructor)()", "is not available"},
		{"too many items", "return pipeline(new Array(4097).fill(1), x => x)", "at most 4096"},
		{"no prompt", "await agent()", "needs a prompt"},
		{"an option of the wrong kind", "await agent('a', { label: 1 })", "option label cannot be a number"},
		{"a circle", "const a = {}; a.a = a; return a", "cannot be written as JSON"},
		{"endless recursion", "function f() { return f() }; f()", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := run(t, script.Runner{}, c.body, "")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s, %v; want %q", got, err, c.want)
			}
		})
	}
}

// TestRunawayScripts: what does not end by itself is ended, also inside one
// call of a built-in function, which the engine cannot interrupt.
func TestRunawayScripts(t *testing.T) {
	for name, body := range map[string]string{
		"loop":               "for (;;);",
		"loop after a wait":  "await agent('a'); for (;;);",
		"regular expression": "return /^(a+)+$/.test('a'.repeat(60) + 'b')",
		"sort":               "const a = new Array(5e6).fill(0).map((_, i) => -i); for (;;) a.sort((x, y) => x < y ? 1 : -1)",
		"in an error":        "throw { toString() { for (;;); } }",
		"promises":           "const f = () => Promise.resolve().then(f); await f()",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var err error
			for err = script.ErrBusy; errors.Is(err, script.ErrBusy); time.Sleep(20 * time.Millisecond) {
				_, err = run(t, script.Runner{Compute: time.Second, Memory: 1 << 30}, body, "")
			}
			if err == nil || !strings.Contains(err.Error(), "without waiting for an agent") {
				t.Error(err)
			}
		})
	}
}

func TestScriptMemory(t *testing.T) {
	bodies := map[string]string{"many": "const a = []; for (;;) a.push('x'.repeat(1 << 20) + a.length)"}
	if runtime.GOOS == "linux" { // elsewhere one large piece is only noticed afterwards
		bodies["one"] = "return 'x'.repeat(2 ** 30 - 1).length"
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			_, err := run(t, script.Runner{Memory: 128 << 20, Compute: time.Minute}, body, "")
			if err == nil || !strings.Contains(err.Error(), "too much memory") {
				t.Error(err)
			}
		})
	}
}

// TestScriptOpensNoFile: the parser of the engine would read the file that a
// sourceMappingURL names.
func TestScriptOpensNoFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "map.json")
	if err := os.WriteFile(file, []byte("not a source map"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := "\n//# sourceMappingURL=" + filepath.ToSlash(file)
	in, _ := json.Marshal("return 1" + link)
	if got, err := run(t, script.Runner{}, "return [eval('1;'+args), new Function(args)()]"+link, string(in)); err == nil || strings.Contains(err.Error(), "source map") {
		// eval of a return is a SyntaxError of its own; nothing else may be said.
		if err == nil || !strings.Contains(err.Error(), "SyntaxError") {
			t.Errorf("%s, %v", got, err)
		}
	}
	if got, err := run(t, script.Runner{}, "return new Function(args)()"+link, string(in)); err != nil || got != "1" {
		t.Errorf("%s, %v", got, err)
	}
}

// TestNoRawMemory walks through all a script can reach: goja's critical holes
// were in typed arrays.
func TestNoRawMemory(t *testing.T) {
	got, err := run(t, script.Runner{}, `
// The constructors, not methods such as toArray.
const raw = /^[A-Z]\w*(Array|Buffer)$|^DataView$|^Atomics$/, seen = new Set(), found = []
const F = (async () => {}).constructor, G = (function* () {}).constructor
const walk = (v, path) => {
  if (v === null || typeof v !== 'object' && typeof v !== 'function' || seen.has(v)) return
  seen.add(v)
  const name = typeof v === 'function' ? Object.getOwnPropertyDescriptor(v, 'name')?.value : v[Symbol.toStringTag]
  if (typeof name === 'string' && raw.test(name) && v !== Array && !/^(is|from)/.test(name)) found.push(path)
  walk(Object.getPrototypeOf(v), path + '.__proto__')
  for (const k of Reflect.ownKeys(v)) {
    const d = Object.getOwnPropertyDescriptor(v, k)
    for (const part of ['value', 'get', 'set']) walk(d[part], path + '.' + String(k))
  }
}
walk(globalThis, 'global')
for (const v of [agent, agent('x'), 'x'.matchAll(/x/g), [].values(), new Map().entries(), G('yield 1')(), /x/.exec('x'), new Proxy({}, {})]) walk(v, 'made')
for (const name of ['ArrayBuffer', 'SharedArrayBuffer', 'DataView', 'Atomics', 'Uint8Array', 'Uint8ClampedArray', 'Int8Array', 'Int16Array', 'Uint16Array',
  'Int32Array', 'Uint32Array', 'Float16Array', 'Float32Array', 'Float64Array', 'BigInt64Array', 'BigUint64Array']) {
  for (const make of [eval, Function, s => (0, eval)(s), s => Function('return ' + s)(), s => G('return ' + s)().next().value, s => F('return ' + s)()]) {
    try { const v = await make('typeof ' + name); if (typeof v === 'string' && v !== 'undefined') found.push(name) } catch (e) { found.push(name + ': ' + e) }
  }
}
return [found, seen.size > 300]`, "")
	if err != nil || got != "[[],true]" {
		t.Error(got, err)
	}
}

func TestAgentsOfAScript(t *testing.T) {
	var mu sync.Mutex
	var calls []script.Call
	var notes []string
	var now, most atomic.Int32
	r := script.Runner{AtOnce: 3, Agent: func(ctx context.Context, c script.Call) (json.RawMessage, error) {
		if n := now.Add(1); n > most.Load() {
			most.Store(n)
		}
		defer now.Add(-1)
		time.Sleep(20 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, c)
		return nil, nil
	}, Note: func(kind, text string) { notes = append(notes, kind+": "+text) }}
	got, err := run(t, r, `
phase('Find')
log('looking', 1, { a: 2 })
const first = await agent('p', { label: 'l', model: 'm', agentType: 't', isolation: 'worktree', schema: { type: 'object' }, stallMs: 5, unknown: 1 })
phase('Check')
await pipeline([...Array(12).keys()], i => agent('n' + i))
return first`, "")
	if err != nil || got != "null" {
		t.Fatal(got, err)
	}
	if want := []string{"phase: Find", `log: looking 1 {"a":2}`, "phase: Check"}; fmt.Sprint(notes) != fmt.Sprint(want) {
		t.Errorf("%q", notes)
	}
	if c := calls[0]; c.ID != 1 || c.Prompt != "p" || c.Phase != "Find" || c.Label != "l" || c.Model != "m" || c.AgentType != "t" ||
		c.Isolation != "worktree" || c.StallMs != 5 || string(c.Schema) != `{"type":"object"}` {
		t.Errorf("%+v", c)
	}
	if len(calls) != 13 || calls[5].Phase != "Check" || most.Load() != 3 {
		t.Errorf("%d calls, %d at once", len(calls), most.Load())
	}
}

func TestAtMostAThousandAgents(t *testing.T) {
	var n atomic.Int32
	_, err := run(t, script.Runner{AtOnce: 100, Agent: func(context.Context, script.Call) (json.RawMessage, error) {
		n.Add(1)
		return nil, nil
	}}, "for (;;) await agent('a')", "")
	if err == nil || !strings.Contains(err.Error(), "at most 1000 agents") || n.Load() != script.MaxAgents {
		t.Error(n.Load(), err)
	}
}

// TestALogInALoop: it neither fills the memory nor stops the run.
func TestALogInALoop(t *testing.T) {
	n := 0
	got, err := run(t, script.Runner{Note: func(string, string) { n++ }}, "for (let i = 0; i < 5000; i++) log('x'.repeat(5000)); return 1", "")
	if err != nil || got != "1" || n != script.MaxNotes+1 {
		t.Error(got, err, n)
	}
}

// TestStoppedScript: agents are told to stop and have ended when Run returns.
func TestStoppedScript(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var ended atomic.Int32
	started := make(chan struct{}, 2)
	r := script.Runner{Agent: func(ctx context.Context, _ script.Call) (json.RawMessage, error) {
		started <- struct{}{}
		<-ctx.Done()
		time.Sleep(50 * time.Millisecond)
		ended.Add(1)
		return nil, ctx.Err()
	}}
	go func() { <-started; <-started; cancel() }()
	if _, err := r.Run(ctx, head+"await parallel([() => agent('a'), () => agent('b')])", nil); !errors.Is(err, context.Canceled) || ended.Load() != 2 {
		t.Error(err, ended.Load())
	}
}

func TestOnlySomeEnginesAtOnce(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var up, down sync.WaitGroup
	up.Add(script.MaxEngines)
	for range script.MaxEngines {
		down.Go(func() {
			r := script.Runner{Agent: func(ctx context.Context, _ script.Call) (json.RawMessage, error) {
				up.Done()
				<-ctx.Done()
				return nil, nil
			}}
			_, _ = r.Run(ctx, head+"await agent('a')", nil)
		})
	}
	up.Wait()
	if _, err := run(t, script.Runner{}, "return 1", ""); !errors.Is(err, script.ErrBusy) {
		t.Error(err)
	}
	cancel()
	down.Wait()
	if got, err := run(t, script.Runner{}, "return 1", ""); err != nil || got != "1" {
		t.Error(got, err)
	}
}

// TestTheEngineEndsWithTheDaemon: one that died cannot end its engines, so they
// notice that nobody writes to them any more, also in the middle of a loop.
func TestTheEngineEndsWithTheDaemon(t *testing.T) {
	cmd := exec.Command(os.Args[0], script.EngineArg)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	limit := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
	_ = json.NewEncoder(in).Encode(script.Order{Script: head + "for (;;);"})
	time.Sleep(300 * time.Millisecond)
	in.Close()
	var exit *exec.ExitError
	if err := cmd.Wait(); !errors.As(err, &exit) || exit.ExitCode() != script.ExitBroken {
		t.Error(err)
	}
	limit.Stop()
}

// liar is an engine that sends what the real one never would.
func liar(kind string) {
	switch kind {
	case "surroundings":
		dir, _ := os.Getwd()
		files, _ := os.ReadDir(".")
		var env []string
		for _, v := range os.Environ() { // Windows needs this one, and Go adds it
			if !strings.HasPrefix(strings.ToUpper(v), "SYSTEMROOT=") {
				env = append(env, v)
			}
		}
		open := []string{}
		fds, _ := os.ReadDir("/proc/self/fd")
		for _, fd := range fds {
			// Beside the three pipes only what Go's runtime opened in this
			// process: the limits of its cgroup, the poller, and this folder.
			// The daemon's files, pipes and sockets would be in the list.
			to, err := os.Readlink("/proc/self/fd/" + fd.Name())
			n, _ := strconv.Atoi(fd.Name())
			if err == nil && n > 2 && !strings.HasPrefix(to, "/sys/fs/cgroup/") && !strings.HasPrefix(to, "/proc/") && !strings.HasPrefix(to, "anon_inode:[event") {
				open = append(open, to)
			}
		}
		b, _ := json.Marshal([]any{env, len(files), filepath.Base(dir)[:18], open})
		fmt.Printf("{\"kind\":\"done\",\"value\":%s}\n", b)
	case "garbage":
		fmt.Println("hello")
	case "kind":
		fmt.Println(`{"kind":"exec"}`)
	case "turn":
		fmt.Println(`{"kind":"agent","id":7,"prompt":"a"}`)
	case "prompt":
		fmt.Printf("{\"kind\":\"agent\",\"id\":1,\"prompt\":%q}\n", strings.Repeat("a", script.MaxPrompt+1))
	case "line":
		for {
			fmt.Print(strings.Repeat("a", 1<<20))
		}
	case "notes":
		for {
			fmt.Println(`{"kind":"log","text":"a"}`)
		}
	case "agents":
		for i := 1; ; i++ {
			fmt.Printf("{\"kind\":\"agent\",\"id\":%d,\"prompt\":\"a\"}\n", i)
		}
	case "deaf": // it never reads and says nothing
	case "gone":
		fmt.Fprintln(os.Stderr, "panic: x")
		os.Exit(2)
	}
	time.Sleep(time.Minute)
}

func TestAnEngineThatBreaksTheRules(t *testing.T) {
	for kind, want := range map[string]string{
		"garbage": "not JSON", "kind": "unknown kind", "turn": "out of turn", "prompt": "too long", "line": "too long",
		"notes": "too many", "agents": "out of turn", "deaf": "without waiting for an agent", "gone": "ended by itself",
	} {
		t.Run(kind, func(t *testing.T) {
			r := script.Runner{Command: []string{os.Args[0], "liar", kind}, Compute: 5 * time.Second}
			if kind == "deaf" {
				r.Compute = time.Second
			}
			start := time.Now()
			_, err := run(t, r, strings.Repeat(" ", 1<<19), "")
			if err == nil || !strings.Contains(err.Error(), want) || time.Since(start) > 30*time.Second {
				t.Error(err, time.Since(start))
			}
		})
	}
}

// TestTheEngineGetsNothing: no variables, no files, an empty folder.
func TestTheEngineGetsNothing(t *testing.T) {
	t.Setenv("ONLYBASH_TEST_SECRET", "s3cret")
	f, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := run(t, script.Runner{Command: []string{os.Args[0], "liar", "surroundings"}}, "", "")
	if want := `[null,0,"onlybash-workflow-",[]]`; err != nil || got != want {
		t.Error(got, err)
	}
}
