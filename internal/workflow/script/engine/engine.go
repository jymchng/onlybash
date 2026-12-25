// Package engine is the process in which a workflow script runs. It has the
// JavaScript and talks to package script, which started it, over its input and
// output. A script can start agents, log and return a value, and nothing else:
// it finds no file, no network, no process and no Go object.
package engine

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/workflow/script"
)

//go:embed prelude.js
var prelude string

// maxCalls is how deep functions of a script may call each other.
const maxCalls = 5000

// Main runs the script that in brings first and returns the exit code.
func Main(in io.Reader, out io.Writer) (code int) {
	closeInherited()
	debug.SetMaxStack(256 << 20)
	e := &engine{out: bufio.NewWriter(out), orders: make(chan script.Order, script.MaxAgents+1), waiting: map[int]settle{}}
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintln(os.Stderr, "panic:", r)
			code = script.ExitBroken
		}
	}()
	go e.read(in)
	first := <-e.orders
	limitProcess(first.Memory)
	if err := confine(); err != nil {
		fmt.Fprintln(os.Stderr, script.Unconfined, err)
	}
	go watchMemory(first.Memory)
	value, err := e.run(first)
	switch {
	case e.err != nil:
		return script.ExitBroken
	case err != nil:
		e.send(script.Report{Kind: script.KindError, Text: cut(err.Error())})
	case len(value) > script.MaxResult:
		e.send(script.Report{Kind: script.KindError, Text: fmt.Sprintf("the result is longer than %d bytes", script.MaxResult)})
	default:
		e.send(script.Report{Kind: script.KindDone, Value: value})
	}
	return 0
}

// watchMemory ends the process when it uses more than limit bytes.
func watchMemory(limit int64) {
	if limit <= 0 {
		return
	}
	debug.SetMemoryLimit(limit / 4 * 3) // collect harder before that
	use := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	for range time.Tick(50 * time.Millisecond) {
		metrics.Read(use)
		if use[0].Value.Uint64()-use[1].Value.Uint64() > uint64(limit) {
			os.Exit(script.ExitMemory)
		}
	}
}

type settle struct{ resolve, reject func(any) error }

type engine struct {
	out    *bufio.Writer
	err    error // of writing
	orders chan script.Order

	vm      *goja.Runtime
	waiting map[int]settle // agents
	calls   int
	seen    int // results that arrived
	phase   string
	notes   map[string]int
}

// read brings the orders. When there are none left, whoever started this
// process is gone, and so is it, whatever the script is doing.
func (e *engine) read(in io.Reader) {
	dec := json.NewDecoder(in)
	for {
		var o script.Order
		if err := dec.Decode(&o); err != nil {
			os.Exit(script.ExitBroken)
		}
		e.orders <- o
	}
}

func (e *engine) send(m script.Report) {
	b, err := json.Marshal(m)
	if err == nil {
		e.out.Write(b)
		e.out.WriteByte('\n')
		err = e.out.Flush()
	}
	if err != nil && e.err == nil {
		e.err = err
	}
}

func (e *engine) run(first script.Order) (json.RawMessage, error) {
	body, err := script.Body(first.Script)
	if err != nil {
		return nil, err
	}
	// The parser would open the file that a sourceMappingURL names.
	parsed, err := goja.Parse("workflow", body, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, syntaxProblem(first.Script, err)
	}
	program, err := goja.CompileAST(parsed, true)
	if err != nil {
		return nil, syntaxProblem(first.Script, err)
	}
	e.vm = goja.New()
	e.vm.SetParserOptions(parser.WithDisableSourceMaps) // for eval and Function
	e.vm.SetMaxCallStackSize(maxCalls)
	e.notes = map[string]int{}
	tools, err := e.prepare(first.Args)
	if err != nil {
		return nil, err
	}
	v, err := e.vm.RunProgram(program)
	if err != nil {
		return nil, e.problem(err)
	}
	promise, ok := v.Export().(*goja.Promise)
	if !ok {
		return nil, errors.New("the script did not start")
	}
	for promise.State() == goja.PromiseStatePending {
		if len(e.waiting) == 0 {
			return nil, errors.New("the script waits for something that never happens")
		}
		e.send(script.Report{Kind: script.KindIdle, Seen: e.seen})
		if e.err != nil {
			return nil, e.err
		}
		if err := e.settle(<-e.orders); err != nil {
			return nil, err
		}
	}
	if promise.State() == goja.PromiseStateRejected {
		return nil, e.thrown(promise.Result())
	}
	result, _ := goja.AssertFunction(tools.Get("result"))
	text, err := result(goja.Undefined(), promise.Result())
	if err != nil {
		return nil, e.problem(err)
	}
	return json.RawMessage(text.String()), nil
}

func (e *engine) prepare(args json.RawMessage) (*goja.Object, error) {
	host := e.vm.NewObject()
	for name, f := range map[string]func(goja.FunctionCall) goja.Value{
		"agent": e.agent,
		"log":   func(c goja.FunctionCall) goja.Value { return e.note(script.KindLog, c) },
		"phase": func(c goja.FunctionCall) goja.Value {
			e.phase = cut(c.Argument(0).String())
			return e.note(script.KindPhase, c)
		},
	} {
		if err := host.Set(name, f); err != nil {
			return nil, err
		}
	}
	v, err := e.vm.RunScript("prelude", prelude)
	if err != nil {
		return nil, err
	}
	start, _ := goja.AssertFunction(v)
	v, err = start(goja.Undefined(), host, e.vm.GlobalObject(), e.vm.ToValue(script.MaxItems))
	if err != nil {
		return nil, err
	}
	tools := v.ToObject(e.vm)
	if len(args) > 0 {
		set, _ := goja.AssertFunction(tools.Get("args"))
		_, err = set(goja.Undefined(), e.vm.ToValue(string(args)))
	} else {
		err = e.vm.Set("args", goja.Undefined())
	}
	return tools, err
}

func (e *engine) agent(c goja.FunctionCall) goja.Value {
	prompt, options := c.Argument(0).String(), c.Argument(1).String()
	switch {
	case e.calls >= script.MaxAgents:
		panic(e.vm.NewTypeError("a workflow may start at most %d agents", script.MaxAgents))
	case len(prompt) > script.MaxPrompt:
		panic(e.vm.NewTypeError("the prompt of agent() is longer than %d bytes", script.MaxPrompt))
	case len(options) > script.MaxOption:
		panic(e.vm.NewTypeError("the options of agent() are longer than %d bytes", script.MaxOption))
	}
	e.calls++
	promise, resolve, reject := e.vm.NewPromise()
	e.waiting[e.calls] = settle{resolve, reject}
	e.send(script.Report{Kind: script.KindAgent, ID: e.calls, Prompt: prompt, Options: json.RawMessage(options), Phase: e.phase})
	return e.vm.ToValue(promise)
}

func (e *engine) settle(o script.Order) error {
	s, ok := e.waiting[o.ID]
	if !ok {
		return nil
	}
	delete(e.waiting, o.ID)
	e.seen++
	if o.Error != "" {
		return e.problem(s.reject(o.Error))
	}
	value := string(o.Value)
	if value == "" {
		value = "null"
	}
	return e.problem(s.resolve(value))
}

// note passes on a log line or a phase: only the first MaxNotes, or a loop that
// logs would fill whatever keeps them.
func (e *engine) note(kind string, c goja.FunctionCall) goja.Value {
	e.notes[kind]++
	switch n := e.notes[kind]; {
	case n <= script.MaxNotes:
		e.send(script.Report{Kind: kind, Text: cut(c.Argument(0).String())})
	case n == script.MaxNotes+1:
		e.send(script.Report{Kind: kind, Text: "(more is not shown)"})
	}
	return goja.Undefined()
}

func cut(s string) string {
	if len(s) <= script.MaxNote {
		return s
	}
	n := script.MaxNote
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// problem is what a script's error says to the person: without the engine's
// own lines.
func (e *engine) problem(err error) error {
	var ex *goja.Exception
	if errors.As(err, &ex) {
		return e.thrown(ex.Value())
	}
	return err
}

// thrown describes what a script threw. Reading it can run the script's code.
func (e *engine) thrown(v goja.Value) error {
	text := "the script failed"
	e.vm.Try(func() {
		text = v.String()
		obj, ok := v.(*goja.Object)
		if !ok {
			return
		}
		for _, l := range strings.Split(obj.Get("stack").String(), "\n") {
			if _, at, ok := strings.Cut(l, "workflow:"); ok {
				line, _, _ := strings.Cut(at, ":")
				text += " (line " + line + ")"
				return
			}
		}
	})
	return errors.New(text)
}

// syntaxProblem adds the line that could not be read.
func syntaxProblem(src string, err error) error {
	text, line := err.Error(), 0
	var c *goja.CompilerSyntaxError
	if errors.As(err, &c) && c.File != nil {
		text, line = "SyntaxError: "+c.Message, c.File.Position(c.Offset).Line
	}
	lines := strings.Split(src, "\n")
	if line < 1 || line > len(lines) {
		return errors.New(text)
	}
	shown := strings.TrimSpace(lines[line-1])
	if strings.Contains(shown, "import") {
		text += "; a workflow cannot load modules"
	}
	return errs.Errorf("%s\n  line %d: %s", text, line, cut(shown))
}
