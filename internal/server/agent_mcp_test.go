package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
)

// toolServer is an MCP server with one tool, t. hits counts what reaches it.
func toolServer(t *testing.T) (url string, hits *atomic.Int32) {
	hits = &atomic.Int32{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		var req struct{ ID json.RawMessage }
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"tools":[{"name":"t","inputSchema":{"type":"object"}}],"content":[]}}`, req.ID)
	}))
	t.Cleanup(ts.Close)
	return ts.URL, hits
}

func ownServer(name, url string) string {
	return "mcpServers:\n  - " + name + ":\n      type: http\n      url: " + url + "\n      alwaysLoad: true\n"
}

func (h *defsHarness) listed(name string) mcp.Status {
	h.t.Helper()
	var list api.MCPList = h.srv.ext.MCP(h.t.Context(), h.project, "", nil)
	for _, s := range list.Servers {
		if s.Name == name {
			return s
		}
	}
	h.t.Fatalf("%s is not in %+v", name, list)
	return mcp.Status{}
}

// Card #433: a server written out in a project's agent file starts only once
// the person approved what it is now.
func TestProjectAgentServerNeedsApproval(t *testing.T) {
	h := newDefsHarness(t, slices.Repeat([]model.FakeTurn{{Text: "done"}}, 9)...)
	url, hits := toolServer(t)
	h.agent("dev", ownServer("db", url+"/one"))
	// Nothing but an approval of this very server counts.
	h.settings(`{"enableAllProjectMcpServers":true,"enabledMcpjsonServers":["db","agent:dev:db"]}`)
	h.file(`{"mcpServers":{"db":{"type":"http","url":"`+url+`/one","alwaysLoad":true}}}`, ".mcp.json")
	if err := config.ApproveProjectMCP(h.project, "db", true, ""); err != nil {
		t.Fatal(err)
	}
	h.file(`{"mcpServers":{}}`, ".mcp.json")
	has := func() bool {
		reqs := h.fake.Requests()
		return slices.Contains(offered(reqs[len(reqs)-1]), "mcp__db__t")
	}
	refused := func(when string) {
		t.Helper()
		before := hits.Load()
		_, _, started := h.run(h.parent, "dev")
		w, _ := started["warnings"].([]string)
		if hits.Load() != before || has() || len(w) != 1 || !strings.Contains(w[0], `"db" waits for your approval`) || !strings.Contains(w[0], "agent:dev:db") {
			t.Errorf("%s: %d requests, %q", when, hits.Load()-before, w)
		}
		// The agent hears why, or it looks for its tools elsewhere.
		reqs := h.fake.Requests()
		if last := reqs[len(reqs)-1].Messages; !strings.Contains(last[len(last)-1].Reminder, "MCP server db is not connected: it waits for the user's approval") {
			t.Errorf("%s: the agent is not told: %q", when, last[len(last)-1].Reminder)
		}
		if s := h.listed("agent:dev:db"); s.State != mcp.StateNeedsApproval || s.Target != url+"/"+when || !strings.Contains(s.Whole, s.Target) || !strings.HasSuffix(s.Source, "dev.md") || hits.Load() != before {
			t.Errorf("%s: %+v", when, s)
		}
	}
	approve := func(hash string) error { return config.ApproveProjectMCP(h.project, "agent:dev:db", true, hash) }
	refused("one")
	shown := h.listed("agent:dev:db").ApprovalHash
	if err := approve(shown); err != nil {
		t.Fatal(err)
	}
	before := hits.Load()
	if s := h.listed("agent:dev:db"); s.State != mcp.StateIdle || hits.Load() != before {
		t.Errorf("a list started it: %+v", s)
	}
	child, _, started := h.run(h.parent, "dev")
	if hits.Load() == before || !has() || started["warnings"] != nil {
		t.Errorf("approved: %v %v", offered(h.fake.Requests()[1]), started["warnings"])
	}
	// It is this agent's alone: not the conversation's, not another agent's,
	// not that of an agent it starts.
	h.agent("other", "")
	before = hits.Load()
	for _, parent := range []*core.Task{h.parent, child} {
		if h.run(parent, "other"); has() || hits.Load() != before {
			t.Error("another agent has the server")
		}
	}
	// Changed: asked again, and what was shown before approves nothing.
	h.agent("dev", ownServer("db", url+"/two"))
	refused("two")
	if err := approve(shown); err == nil {
		t.Error("an approval of the old server was taken for the new one")
	}
	refused("two")
	// The same server in another agent is another decision.
	h.agent("dev", "")
	h.agent("dev2", ownServer("db", url+"/one"))
	before = hits.Load()
	if h.run(h.parent, "dev2"); has() || hits.Load() != before {
		t.Error("an approval for one agent counted for another")
	}
	// Taken back.
	h.agent("dev", ownServer("db", url+"/one"))
	if err := config.ApproveProjectMCP(h.project, "agent:dev:db", false, ""); err != nil {
		t.Fatal(err)
	}
	refused("one")
}

// The person's own files and --agents start theirs, unless the rules for
// servers say no.
func TestOwnAgentServer(t *testing.T) {
	h := newDefsHarness(t, slices.Repeat([]model.FakeTurn{{Text: "done"}}, 9)...)
	url, hits := toolServer(t)
	h.write(filepath.Join(h.home, "agents", "mine.md"), "mine", "tools: Bash\n"+ownServer("db", url))
	flag := *h.parent
	flag.Metadata = map[string]string{ProjectDirKey: h.project, "strict_mcp_config": "true",
		agentsKey: `{"given":{"description":"d","prompt":"p","mcpServers":[{"db":{"type":"http","url":"` + url + `","alwaysLoad":true}}]}}`}
	strict := flag
	for i, c := range []struct {
		parent *core.Task
		name   string
		want   bool
	}{{h.parent, "mine", true}, {&strict, "mine", false}, {&flag, "given", true}} {
		before := hits.Load()
		h.run(c.parent, c.name)
		reqs := h.fake.Requests()
		if tools := offered(reqs[len(reqs)-1]); slices.Contains(tools, "mcp__db__t") != c.want || (hits.Load() > before) != c.want {
			t.Errorf("%d: %q, %d requests", i, tools, hits.Load()-before)
		}
	}
	h.settings(`{"deniedMcpServers":[{"serverName":"db"}]}`)
	before := hits.Load()
	_, _, started := h.run(h.parent, "mine")
	if w, _ := started["warnings"].([]string); hits.Load() != before || len(w) != 1 || !strings.Contains(w[0], `"db" is blocked by deniedMcpServers`) {
		t.Errorf("a denied one: %q", w)
	}
}

// With --agent the conversation has them, in every turn, over one connection.
func TestMainAgentServer(t *testing.T) {
	h := newDefsHarness(t, slices.Repeat([]model.FakeTurn{{Text: "done"}}, 9)...)
	url, hits := toolServer(t)
	h.write(filepath.Join(h.home, "agents", "mine.md"), "mine", ownServer("db", url))
	first := h.turn("", map[string]string{core.MetaMainAgent: "mine"}, nil)
	before := hits.Load()
	h.turn(first.SessionID, nil, nil)
	for i, r := range h.fake.Requests() {
		if !slices.Contains(offered(r), "mcp__db__t") {
			t.Errorf("turn %d: %q", i, offered(r))
		}
	}
	if before == 0 || hits.Load() != before {
		t.Errorf("%d requests, then %d", before, hits.Load())
	}
}
