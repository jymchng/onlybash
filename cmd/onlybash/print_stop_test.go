package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/tui"
)

// Card #391: ctrl+c or a kill of -p ends the turn as well. It went on in the
// daemon, where nobody saw what it did next.
func TestPrintStoppedEndsTheTurn(t *testing.T) {
	for _, format := range []string{"text", "json", "stream-json", "closed output"} {
		t.Run(format, func(t *testing.T) {
			dir := filepath.ToSlash(t.TempDir())
			// Not a time: a slow machine may need longer to stop them all.
			const later = "for i in $(seq 600); do [ -e stopped ] && break; sleep 0.1; done; "
			c, _, sid := goalFlowServer(t, model.NewScript(
				model.ScriptStep{ToolCalls: []model.ToolCall{
					gfCall("bash", map[string]any{"command": "cd '" + dir + "'; " + later + "touch background", "run_in_background": true}),
					gfCall("bash", map[string]any{"command": "cd '" + dir + "'; (" + later + "touch child) & touch began; " + later + "touch after"}),
				}},
				model.ScriptStep{Text: "done"},
			))
			limit, stop := context.WithTimeout(context.Background(), 60*time.Second)
			defer stop()
			if err := c.SetPermissionMode(limit, sid, "bypassPermissions"); err != nil {
				t.Fatal(err)
			}
			ctx, kill := context.WithCancel(limit)
			defer kill()
			var out, errb syncBuffer
			var stdout io.Writer = &out
			output, why := format, "interrupted"
			if format == "closed output" {
				stdout, output, why = &oneLine{}, "stream-json", "the output cannot be written"
				kill = func() {}
			}
			go func() {
				for limit.Err() == nil {
					if _, err := os.Stat(dir + "/began"); err == nil {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
				kill()
			}()
			err := tui.Run(ctx, tui.Options{Client: c, AgentID: "agt_g", SessionID: sid, InitialPrompt: "go", Permission: core.PermBypass,
				PrintResult: true, OutputFormat: output, Out: stdout, Err: &errb})
			if err == nil || why != "interrupted" && !errors.Is(err, syscall.EPIPE) {
				t.Fatalf("%v; stdout %s", err, out.String())
			}
			tasks, err := c.ListTasks(limit, map[string]string{"session_id": sid})
			if err != nil || len(tasks) != 1 || tasks[0].State != core.TaskCancelled {
				t.Fatalf("tasks %+v %v", tasks, err)
			}
			if err := os.WriteFile(dir+"/stopped", nil, 0o600); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			for _, name := range []string{"after", "child", "background"} {
				if _, err := os.Stat(dir + "/" + name); err == nil {
					t.Errorf("%s: it went on", name)
				}
			}
			if (format == "json" || format == "stream-json") != strings.Contains(out.String(), `"result":"Interrupted"`) {
				t.Errorf("stdout %s", out.String())
			}
			if errb.String() != "onlybash: "+why+"; the turn was stopped\n" {
				t.Errorf("stderr %q", errb.String())
			}
		})
	}
}

// oneLine is an output that is closed after one line, as by head -1.
type oneLine struct{ n int }

func (o *oneLine) Write(p []byte) (int, error) {
	if o.n++; o.n > 1 {
		return 0, syscall.EPIPE
	}
	return len(p), nil
}

func TestPrintStopCode(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	if stopCode(ctx) != 0 {
		t.Error("not stopped")
	}
	cancel(stopSignal{syscall.SIGTERM})
	if code := stopCode(ctx); code != 143 || !errors.Is(ctx.Err(), context.Canceled) {
		t.Error(code)
	}
}
