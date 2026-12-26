package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
)

// slowServer has one tool, whose call goes on until end is closed.
type slowServer struct {
	started, end chan struct{}
	stopped      chan error // the call was given up
	max          int        // the tool's own limit of a result
	answer       func(ctx context.Context) (string, bool, error)
}

func newSlowServer(answer func(ctx context.Context) (string, bool, error)) *slowServer {
	return &slowServer{started: make(chan struct{}), end: make(chan struct{}), stopped: make(chan error, 1), answer: answer}
}

func (s *slowServer) tool() ExternalTool {
	return ExternalTool{Schema: model.ToolSchema{Name: "mcp__web__shot"}, Server: "web", Tool: "shot", MaxResult: s.max,
		Call: func(ctx context.Context, _ json.RawMessage) (string, bool, error) {
			close(s.started)
			select {
			case <-s.end:
				return s.answer(ctx)
			case <-ctx.Done():
				s.stopped <- ctx.Err()
				return "", false, ctx.Err()
			}
		}}
}

func mainConversation() *Config {
	return &Config{Shells: NewShells(), Session: &core.Session{ID: "ses"},
		Task:      &core.Task{ID: "tsk", Metadata: map[string]string{"interactive": "true"}},
		Execution: core.ExecutionConfig{PermissionMode: core.PermBypass}}
}

func callSlow(ctx context.Context, t *testing.T, cfg *Config, s *slowServer) toolResult {
	t.Helper()
	ws := &Workspace{Workspace: t.TempDir(), Memory: filepath.Join(t.TempDir(), "memory")}
	return NewEngine(Options{}).externalTool(cfg, ws, s.tool()).exec(ctx, json.RawMessage(`{"url":"a"}`))
}

// ended waits for the call in the background and returns what the model hears.
func ended(t *testing.T, cfg *Config, id string) string {
	t.Helper()
	cfg.Shells.wait(context.Background(), id, 20*time.Second)
	return strings.Join(cfg.Shells.TakeNotices("ses"), "\n")
}

func TestLongCallGoesToTheBackground(t *testing.T) {
	t.Setenv(mcpBackgroundKey, "20")
	picture := string(pngHeader(3, 4, 8))
	for name, c := range map[string]struct {
		answer func(ctx context.Context) (string, bool, error)
		want   []string
	}{
		"result": {func(ctx context.Context) (string, bool, error) {
			ShowPicture(ctx, []byte(picture))
			return "all good", false, nil
		}, []string{`MCP call "web - shot"`, "Its result:\nall good\n", "view_image opens it"}},
		"tool's error": {func(context.Context) (string, bool, error) { return "no such page", true, nil }, []string{"It failed:\nno such page"}},
		"server gone":  {func(context.Context) (string, bool, error) { return "", false, errors.New("broken pipe") }, []string{"It failed:\nbroken pipe"}},
		"it panics":    {func(context.Context) (string, bool, error) { panic("oh") }, []string{"It failed:\n"}},
	} {
		cfg, s := mainConversation(), newSlowServer(c.answer)
		turn, over := context.WithCancel(context.Background())
		res := callSlow(turn, t, cfg, s)
		id, _ := res.Data["shell_id"].(string)
		if id == "" || res.IsError {
			t.Fatalf("%s: %+v", name, res)
		}
		if got := resultSummary("mcp__web__shot", res); !strings.HasPrefix(got, "Running in the background") {
			t.Errorf("%s: summary %q", name, got)
		}
		over() // the turn ends, the call goes on
		if info, _ := cfg.Shells.Get(id); info.State != ShellRunning || !info.Background || !info.MCP || cfg.Shells.Running("ses") != 1 {
			t.Errorf("%s: %+v", name, info)
		}
		close(s.end)
		got := ended(t, cfg, id)
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: %q lacks %q", name, got, want)
			}
		}
		if name == "result" {
			path := regexp.MustCompile(`is in (.+); view`).FindStringSubmatch(got)
			if data, err := os.ReadFile(path[1]); err != nil || string(data) != picture {
				t.Errorf("the picture: %v", err)
			}
			if info, _ := cfg.Shells.Get(id); !strings.Contains(info.Output, "all good") {
				t.Errorf("shell_output reads %q", info.Output)
			}
		}
	}
}

func TestStopACallInTheBackground(t *testing.T) {
	t.Setenv(mcpBackgroundKey, "20")
	cfg, s := mainConversation(), newSlowServer(nil)
	id, _ := callSlow(context.Background(), t, cfg, s).Data["shell_id"].(string)
	if _, ran := cfg.Shells.Kill(id); !ran {
		t.Fatal("it did not run")
	}
	if err := <-s.stopped; err == nil {
		t.Error("the call went on")
	}
	if got := ended(t, cfg, id); !strings.Contains(got, "was stopped by the user") {
		t.Errorf("%q", got)
	}
}

// Whoever has nobody to go on for waits for the result, and stopping the turn
// stops the call.
func TestCallsThatStay(t *testing.T) {
	for name, set := range map[string]func(*Config){
		"subagent":     func(c *Config) { c.Task.ParentTaskID = "tsk_0" },
		"print mode":   func(c *Config) { c.Task.Metadata = nil },
		"turned off":   func(*Config) { t.Setenv(mcpBackgroundKey, "0") },
		"no tasks":     func(*Config) { t.Setenv("ONLYBASH_DISABLE_BACKGROUND_TASKS", "1") },
		"before then":  func(*Config) { t.Setenv(mcpBackgroundKey, "60000") },
		"turn stopped": func(*Config) { t.Setenv(mcpBackgroundKey, "60000") },
	} {
		t.Setenv("ONLYBASH_DISABLE_BACKGROUND_TASKS", "")
		t.Setenv(mcpBackgroundKey, "1")
		cfg, s := mainConversation(), newSlowServer(func(context.Context) (string, bool, error) { return "fine", false, nil })
		set(cfg)
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			<-s.started
			time.Sleep(50 * time.Millisecond)
			if name == "turn stopped" {
				cancel()
				return
			}
			close(s.end)
		}()
		res := callSlow(ctx, t, cfg, s)
		if got, _ := res.Data["content"].(string); name != "turn stopped" && got != "fine" || name == "turn stopped" && !res.IsError {
			t.Errorf("%s: %+v", name, res)
		}
		if n := len(cfg.Shells.List("ses")); n != 0 {
			t.Errorf("%s: %d shells", name, n)
		}
		cancel()
	}
}

// While the person has a question of the server open the call stays; one that
// comes from the background is declined.
func TestQuestionsOfALongCall(t *testing.T) {
	a := &serverAsker{show: func(context.Context, []core.Question) (map[string]string, error) { return nil, ErrDeclined }}
	a.mu.Lock()
	if a.leave() {
		t.Error("it left with a question open")
	}
	a.mu.Unlock()
	if !a.leave() {
		t.Fatal("it stays")
	}
	a.show = func(context.Context, []core.Question) (map[string]string, error) {
		t.Error("the person was asked")
		return nil, ErrDeclined
	}
	if _, ok := a.ask(context.Background(), &mcp.Form{}); ok || !strings.Contains(a.said, "in the background") {
		t.Errorf("%q", a.said)
	}
}
