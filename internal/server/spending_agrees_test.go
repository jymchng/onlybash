package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// Card #470: the sums agree with what the provider billed. A stand-in speaks
// the Anthropic protocol and keeps its own books, with other counts for each
// request: cached tokens, a request refused before any answer (529), an answer
// that breaks off and is asked for again, and two conversations at once.
func TestSpendingAgreesWithTheProvider(t *testing.T) {
	t.Setenv("ONLYBASH_MAX_RETRIES", "3")
	var mu sync.Mutex
	billed, requests := map[string]model.Usage{}, 0
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.HasSuffix(r.URL.Path, "/messages") {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Stream   bool `json:"stream"`
			Messages []struct {
				Role string `json:"role"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(body, &req)
		who := "first"
		if strings.Contains(string(body), "second conversation") {
			who = "second"
		}
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		if n%5 == 2 {
			w.WriteHeader(529)
			_, _ = w.Write([]byte(`{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`))
			return
		}
		u := model.Usage{InputTokens: int64(100 + n), OutputTokens: int64(10 + n), CacheRead: int64(1000 * n), CacheWrite: int64(7 * n)}
		if !req.Stream {
			mu.Lock()
			billed[who] = plus(billed[who], u)
			mu.Unlock()
			fmt.Fprintf(w, `{"id":"m","role":"assistant","model":"m-1","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":%d,"output_tokens":%d,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d}}`,
				u.InputTokens, u.OutputTokens, u.CacheRead, u.CacheWrite)
			return
		}
		broken := n%5 == 3
		if broken {
			u.OutputTokens = 4 // what it says at the start is all there is
		}
		mu.Lock()
		billed[who] = plus(billed[who], u)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(format string, args ...any) { fmt.Fprintf(w, "data: "+format+"\n\n", args...) }
		send(`{"type":"message_start","message":{"id":"m","role":"assistant","model":"m-1","usage":{"input_tokens":%d,"output_tokens":4,"cache_read_input_tokens":%d,"cache_creation_input_tokens":%d}}}`, u.InputTokens, u.CacheRead, u.CacheWrite)
		if broken {
			send(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"a part"}}`)
			return
		}
		stop := "end_turn"
		if len(req.Messages) < 7 { // a few tool calls, then the answer
			stop = "tool_use"
			send(`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"c%d","name":"bash","input":{}}}`, n)
			send(`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"true\"}"}}`)
		} else {
			send(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"done"}}`)
		}
		send(`{"type":"message_delta","delta":{"stop_reason":"%s"},"usage":{"output_tokens":%d}}`, stop, u.OutputTokens)
		send(`{"type":"message_stop"}`)
	}))
	defer provider.Close()

	home := t.TempDir()
	t.Setenv("ONLYBASH_HOME", home)
	settings := fmt.Sprintf(`{"provider":"standin","providers":{"standin":{"api":"anthropic","auth":"none","baseUrl":%q,"model":"m-1"}},
		"modelPricing":{"m-1":{"input":3,"output":15,"cacheRead":0.3,"cacheWrite":3.75}}}`, provider.URL)
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Executor, cfg.DataDir, cfg.MachineID, cfg.Transport, cfg.LeaseTTL = "local", t.TempDir(), "machine-test", "memory", 30*time.Second
	srv, err := New(context.Background(), cfg, Options{Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	ctx, now := context.Background(), core.Now()
	sessions := map[string]string{}
	tasks := map[string]*core.Task{}
	for _, who := range []string{"first", "second"} {
		agent := &core.Agent{ID: "agt_" + who, Name: who, Model: "m-1", Provider: "standin", Runtime: core.RuntimeFreehand,
			Execution: core.ExecutionConfig{Mode: core.ModeAutonomous, PermissionMode: core.PermBypass}, Sandbox: core.SandboxConfig{Executor: "local"}, Version: 1, CreatedAt: now, UpdatedAt: now}
		task := &core.Task{ID: "tsk_" + who, AgentID: agent.ID, State: core.TaskAccepted, Input: "the " + who + " conversation", CreatedAt: now, Version: 1,
			Metadata: map[string]string{ProjectDirKey: "/work/" + who}}
		if err := srv.Store.CreateAgent(ctx, agent); err != nil {
			t.Fatal(err)
		}
		if err := srv.Store.CreateTask(ctx, task); err != nil {
			t.Fatal(err)
		}
		tasks[who] = task
	}
	for _, task := range tasks {
		if err := srv.executor.Run(ctx, task.ID); err != nil {
			t.Fatal(err)
		}
	}
	for who, task := range tasks {
		got := waitTask(t, srv, task.ID)
		if got.State != core.TaskCompleted {
			t.Fatalf("%s: %s %q", who, got.State, got.Error)
		}
		sessions[who] = got.SessionID
	}
	srv.executor.Close() // titles are asked for beside the turns
	srv.ledger.flush()

	rows, err := srv.Store.ListConversationSpending(ctx, "", "", 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("%+v %v", rows, err)
	}
	mu.Lock()
	defer mu.Unlock()
	var all model.Usage
	for who, u := range billed {
		all = plus(all, u)
		for _, row := range rows {
			if row.Session == sessions[who] && !agrees(row, u) {
				t.Errorf("%s: billed %+v, counted %+v", who, u, row)
			}
		}
	}
	perDay, err := srv.Store.ListSpending(ctx, "")
	if sum := sumSpending(perDay); err != nil || !agrees(sum, all) {
		t.Errorf("%d requests: billed %+v, counted %+v %v", requests, all, sum, err)
	}
	if requests < 10 {
		t.Errorf("only %d requests: too few for a refusal and a broken answer in each conversation", requests)
	}
}

func plus(a, b model.Usage) model.Usage {
	a.InputTokens += b.InputTokens
	a.OutputTokens += b.OutputTokens
	a.CacheRead += b.CacheRead
	a.CacheWrite += b.CacheWrite
	return a
}

func agrees(s core.Spending, u model.Usage) bool {
	usd := (3*float64(u.InputTokens) + 15*float64(u.OutputTokens) + 0.3*float64(u.CacheRead) + 3.75*float64(u.CacheWrite)) / 1e6
	return s.InputTokens == u.InputTokens && s.OutputTokens == u.OutputTokens && s.CacheReadTokens == u.CacheRead && s.CacheWriteTokens == u.CacheWrite &&
		s.UnpricedTokens == 0 && s.CostUSD > usd-1e-9 && s.CostUSD < usd+1e-9
}
