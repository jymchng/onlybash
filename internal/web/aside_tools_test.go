package web

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	testlab "github.com/jymchng/onlybash/test/lab"
)

// A side question from a browser has no tools, also none of an MCP server
// that a rule allows, and runs in the mode that the conversation is in now.
func TestAsideHasNoTools(t *testing.T) {
	servers, calls := testlab.ToolServer(t)
	var l *lab
	var mu sync.Mutex
	offered := map[string]bool{}
	var modes []core.PermissionMode
	var paidBy []string
	before := map[string]bool{}
	l = newLab(t, func(ctx context.Context, req model.Request) model.Message {
		last := lastSaid(req)
		if !strings.Contains(last, "call it") || req.Messages[len(req.Messages)-1].Role == model.RoleTool {
			return say("done")
		}
		who := "turn"
		if strings.Contains(last, "aside") {
			who = "aside"
		}
		mu.Lock()
		defer mu.Unlock()
		offered[who] = slices.ContainsFunc(req.Tools, func(d model.ToolSchema) bool { return strings.HasPrefix(d.Name, "mcp") })
		if who == "aside" {
			all, _ := l.api.ListSessions(ctx, nil)
			for _, s := range all {
				if before[s.ID] {
					continue
				}
				tasks, _ := l.web.turns(ctx, s.ID)
				for _, k := range tasks {
					modes = append(modes, k.Execution.PermissionMode)
					paidBy = append(paidBy, k.Metadata[core.MetaAsideOf])
				}
			}
		}
		return model.Message{ToolCalls: []model.ToolCall{{ID: "call_" + who, Name: "mcp__srv__t", Arguments: "{}"}}}
	})
	b := l.browser()
	var k *core.Task
	l.until("the server is there, for the turn itself", func() bool {
		k = l.over(l.turn("call it", core.PermBypass, map[string]string{"mcp_config": servers, "allowed_tools": "mcp__srv__t"}).ID)
		return calls.Load() > 0
	})
	ran := calls.Load()
	all, err := l.api.ListSessions(context.Background(), nil)
	if err != nil || !offered["turn"] {
		t.Fatalf("offered %v, %v", offered["turn"], err)
	}
	for _, s := range all {
		before[s.ID] = true
	}
	if err := l.api.SetPermissionMode(context.Background(), k.SessionID, "manual"); err != nil {
		t.Fatal(err)
	}
	if st, body := b.do("POST", "/web/sessions/"+k.SessionID+"/aside", map[string]string{"question": "aside, call it"}, nil); st != 200 {
		t.Errorf("%d %s", st, body)
	}
	mu.Lock()
	defer mu.Unlock()
	if offered["aside"] || calls.Load() != ran {
		t.Errorf("the side question: offered %v, ran %d times", offered["aside"], calls.Load()-ran)
	}
	if len(modes) == 0 || slices.ContainsFunc(modes, func(m core.PermissionMode) bool { return m != core.PermManual }) {
		t.Errorf("it ran in %q", modes)
	}
	if slices.ContainsFunc(paidBy, func(id string) bool { return id != k.SessionID }) {
		t.Errorf("its cost counts for %q, not for %s", paidBy, k.SessionID)
	}
}

// A side question whose turn fails says why: the daemon did answer.
func TestAsideWithoutAnAnswer(t *testing.T) {
	l := newLab(t, nil)
	dir := filepath.Join(os.Getenv("ONLYBASH_HOME"), "skills", "runs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: runs\ndescription: runs\n---\n!`echo hi`\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	st, body := l.browser().do("POST", "/web/sessions/"+k.SessionID+"/aside", map[string]string{"question": "/runs"}, nil)
	if st != 502 || !strings.Contains(body, `"no_answer"`) || !strings.Contains(body, "no bash tool") {
		t.Errorf("%d %s", st, body)
	}
}
