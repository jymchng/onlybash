package runtime_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/snapshot"
)

// editHooks are hooks on Edit|Write only.
type editHooks struct{ *fakeHooks }

func (h editHooks) Matches(event, tool string, _ json.RawMessage) bool { return false }
func (h editHooks) ForFiles(event string) bool                         { return h.on[event] != nil }

func fileOf(t *testing.T, req hooks.Request) string {
	t.Helper()
	var in struct{ Path string }
	if err := json.Unmarshal(req.Input, &in); err != nil {
		t.Fatal(err)
	}
	return req.Tool + " " + filepath.Base(in.Path)
}

// Card #504: the hook that nearly everybody brings along from Claude Code, a
// formatter on Edit|Write, never ran, because files are changed with bash.
func TestEditHooksHearOfChangedFiles(t *testing.T) {
	var heard []string
	h := editHooks{&fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PostToolUse: func(req hooks.Request) hooks.Outcome {
		heard = append(heard, fileOf(t, req))
		if strings.HasSuffix(heard[len(heard)-1], "b.go") {
			return hooks.Outcome{Decision: hooks.Block, Reason: "b does not compile"}
		}
		return hooks.Outcome{}
	}}}}
	tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": "make fix"})), done())
	tr.cfg.Hooks, tr.cfg.Modes = h, runtime.NewModes()
	no := false
	tr.cfg.Execution.PermissionMode, tr.cfg.BashEditDiff = core.PermBypass, &no // the person sees no diff, the hook runs all the same
	tr.cfg.FileChanges = func(context.Context, string) func(context.Context) *snapshot.Changes {
		return func(context.Context) *snapshot.Changes {
			return &snapshot.Changes{Paths: []string{"/w/a.go", "/w/b.go", "/w/gone.go"}, Created: []string{"/w/b.go"}, Deleted: []string{"/w/gone.go"},
				Files: []snapshot.FileChange{{Path: "/w/a.go", Name: "a.go", Added: 1, Lines: []string{"@@ -1,0 +1 @@", "+x"}}}}
		}
	}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(heard, ", "); got != "edit a.go, write b.go" {
		t.Fatalf("the hook heard of %q", got)
	}
	response, _ := json.Marshal(h.reqs[0].Response)
	if !strings.Contains(string(response), `"filePath":"/w/a.go"`) || !strings.Contains(string(response), `"structuredPatch":[{"lines":["+x"]`) {
		t.Errorf("%s", response)
	}
	if result := toolResults(tr.script.requests[1])[0]; !strings.Contains(result, "b.go: b does not compile") {
		t.Errorf("the model does not know: %s", result)
	}
	for _, ev := range tr.events {
		if ev.Type == "tool.end" && ev.Data["changes"] != nil {
			t.Error("the person turned the diff off")
		}
	}
}

func numbered(n int) string {
	var all []string
	for i := range n {
		all = append(all, "f"+strconv.Itoa(i))
	}
	return strings.Join(all, " ")
}

func TestEditHooksGuardNamedFiles(t *testing.T) {
	for _, c := range []struct {
		cmd, heard string
		ran        int
	}{
		{"echo A=1 > .env", "write .env", 0},
		{"sed -i s/a/b/ main.go && echo x > new.txt", "edit main.go, write new.txt", 1},
		{"make", "", 1},
		{"cat .env", "", 1},
		{"echo A=1 > alias", "edit alias, edit .env", 0}, // a link to it
		{"touch" + strings.Repeat(" main.go", 60), "edit main.go", 1},
		{"touch " + numbered(50) + " .env", "", 0}, // too many to ask about
	} {
		var heard []string
		h := editHooks{&fakeHooks{on: map[string]func(hooks.Request) hooks.Outcome{hooks.PreToolUse: func(req hooks.Request) hooks.Outcome {
			if req.Tool == "bash" {
				return hooks.Outcome{}
			}
			heard = append(heard, fileOf(t, req))
			if strings.HasSuffix(heard[len(heard)-1], ".env") {
				return hooks.Outcome{Decision: hooks.Block, Reason: "protected"}
			}
			return hooks.Outcome{Decision: hooks.Allow} // of the file, not of the command
		}}}}
		tr := newTestRun(t, toolTurn(call("c1", "bash", map[string]any{"command": c.cmd})), done())
		if err := os.WriteFile(filepath.Join(tr.cfg.Workspace, "main.go"), []byte("a"), 0o600); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(c.cmd, "alias") {
			if err := os.WriteFile(filepath.Join(tr.cfg.Workspace, ".env"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(".env", filepath.Join(tr.cfg.Workspace, "alias")); err != nil {
				continue // Windows without the right to
			}
		}
		tr.cfg.Hooks, tr.cfg.Modes, tr.cfg.Execution.PermissionMode = h, runtime.NewModes(), core.PermBypass
		if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(heard, ", "); got != c.heard || ran(tr) != c.ran {
			t.Errorf("%q: heard of %q, ran %d times", c.cmd, got, ran(tr))
		}
		if result := toolResults(tr.script.requests[1])[0]; c.ran == 0 && !strings.Contains(result, "protected") && !strings.Contains(result, "more than 50 files") {
			t.Errorf("%q: %s", c.cmd, result)
		}
	}
}
