package main

import (
	"bytes"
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
