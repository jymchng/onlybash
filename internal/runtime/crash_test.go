package runtime

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/crash"
	"github.com/jymchng/onlybash/internal/model"
)

func TestToolThatPanicsFailsLikeAnyTool(t *testing.T) {
	dir := t.TempDir()
	// No nil pointer here: Go on Windows can die of a hardware fault, even a
	// recovered one, on processors with AMX (golang/go#81238).
	tools := newToolRegistry()
	tools.tools["bash"] = tool{exec: func(context.Context, json.RawMessage) toolResult { panic("a mistake") }}
	out := safeDispatch(context.Background(), &Config{Crashes: &crash.Log{Dir: dir}}, &runState{tools: tools}, model.ToolCall{Name: "bash"})
	logs, _ := filepath.Glob(filepath.Join(dir, "crash-*.log"))
	if !out.IsError || len(logs) != 1 || !strings.Contains(out.encode(), filepath.Base(logs[0])) {
		t.Fatalf("%+v, logs %q", out, logs)
	}
	if b, _ := os.ReadFile(logs[0]); !strings.Contains(string(b), "In: the tool bash") {
		t.Fatalf("%s", b)
	}
}
