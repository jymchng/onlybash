package main

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// timedWriter notes when a text was first written.
type timedWriter struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	want string
	seen time.Time
}

func (w *timedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf.Write(p)
	if w.seen.IsZero() && strings.Contains(w.buf.String(), w.want) {
		w.seen = time.Now()
	}
	return len(p), nil
}

// PRD-048: `run --verbose` shows a real command's output on stderr while it
// runs; stdout, a silent command and --json show nothing more than before.
func TestRunVerboseLiveOutput(t *testing.T) {
	const loud = `printf '\033[32mstep one\033[0m\n10%%\r60%%\n'; sleep 1.5; `
	for _, tc := range []struct {
		name, command string
		flags         []string
		live          bool
	}{
		{"shown", loud + "true", []string{"--verbose"}, true},
		{"failing", loud + "exit 3", []string{"--verbose"}, true},
		{"silent", "sleep 0.6", []string{"--verbose"}, false},
		{"json", loud + "true", []string{"--verbose", "--json"}, false},
		{"not verbose", loud + "true", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, url, _ := goalFlowServer(t, model.NewScript(
				model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": tc.command})}},
				model.ScriptStep{Text: "the answer"},
			))
			var out bytes.Buffer
			errOut := &timedWriter{want: "  ⎿ step one\n  ⎿ 60%\n"}
			args := append([]string{"--server", url, "--agent", "agt_g"}, tc.flags...)
			code := runRun(append(args, "go"), &out, errOut)
			ended := time.Now()
			got := errOut.buf.String()
			if code != exitOK {
				t.Fatalf("exit %d: %q", code, got)
			}
			if tc.name == "json" {
				if !strings.HasPrefix(out.String(), "{") {
					t.Fatalf("stdout %q", out.String())
				}
			} else if out.String() != "the answer\n" {
				t.Fatalf("stdout %q", out.String())
			}
			if !tc.live {
				if strings.Contains(got, "⎿") {
					t.Fatalf("stderr %q", got)
				}
				return
			}
			if strings.Count(got, "⎿") != 2 || errOut.seen.IsZero() {
				t.Fatalf("stderr %q", got)
			}
			if early := ended.Sub(errOut.seen); early < 500*time.Millisecond {
				t.Fatalf("shown only %s before the end", early)
			}
		})
	}
}

// A command that prints an error and exits at once: the lines reach stderr
// once, with `run --verbose` and with `-p --verbose`; JSON formats and stdout
// do not change.
func TestVerboseShowsLastLines(t *testing.T) {
	for _, tc := range []struct {
		name  string
		run   func(args []string, stdout, stderr io.Writer) int
		flags []string
		want  string
	}{
		{"run", runRun, []string{"--verbose"}, "  ⎿ compiling\n  ⎿ main.go:3: undefined: x\n"},
		{"print", launchPrint, []string{"-p", "--verbose"}, "  ⎿ compiling\n  ⎿ main.go:3: undefined: x\n"},
		{"json", launchPrint, []string{"-p", "--verbose", "--output-format", "json"}, ""},
		{"stream-json", launchPrint, []string{"-p", "--verbose", "--output-format", "stream-json"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, url, _ := goalFlowServer(t, model.NewScript(
				model.ScriptStep{ToolCalls: []model.ToolCall{gfCall("bash", map[string]any{"command": "exec 2>&1; echo compiling; echo 'main.go:3: undefined: x' >&2; exit 2"})}},
				model.ScriptStep{Text: "the answer"},
			))
			var out, errOut bytes.Buffer
			args := append([]string{"--server", url, "--agent", "agt_g"}, tc.flags...)
			if code := tc.run(append(args, "go"), &out, &errOut); code != exitOK {
				t.Fatalf("exit %d: %q", code, errOut.String())
			}
			var live strings.Builder
			for _, line := range strings.SplitAfter(errOut.String(), "\n") {
				if strings.HasPrefix(line, "  ⎿") {
					live.WriteString(line)
				}
			}
			if live.String() != tc.want {
				t.Fatalf("live lines %q, want %q (stderr %q)", live.String(), tc.want, errOut.String())
			}
			if tc.want != "" && out.String() != "the answer\n" || strings.Contains(out.String(), "tool.output") || !strings.Contains(out.String(), "the answer") {
				t.Fatalf("stdout %q", out.String())
			}
		})
	}
}

func launchPrint(args []string, stdout, stderr io.Writer) int {
	return launchChat("root", args, stdout, stderr)
}
