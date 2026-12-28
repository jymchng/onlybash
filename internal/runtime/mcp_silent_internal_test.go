package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
)

// A call that went to the background is given up too when its server says
// nothing, and the agent hears which server and after what time.
func TestSilentCallInTheBackgroundEnds(t *testing.T) {
	t.Setenv(mcpBackgroundKey, "20")
	t.Setenv("ONLYBASH_MCP_TOOL_IDLE_TIMEOUT", "1000")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if req.Method == "tools/call" {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":"2025-11-25","capabilities":{},"tools":[{"name":"shot"}]}}`, req.ID)
	}))
	defer ts.Close()
	m := &mcp.Manager{}
	defer m.Close()
	bound, st := m.Tools(t.Context(), []mcp.Entry{{Name: "web", Config: mcp.ServerConfig{URL: ts.URL}}}, "")
	if len(bound) != 1 {
		t.Fatalf("%+v", st)
	}
	cfg := mainConversation()
	ws := &Workspace{Workspace: t.TempDir(), Memory: filepath.Join(t.TempDir(), "memory")}
	res := NewEngine(Options{}).externalTool(cfg, ws, ExternalTool{Schema: model.ToolSchema{Name: "mcp__web__shot"}, Server: "web", Tool: "shot",
		Call: func(ctx context.Context, args json.RawMessage) (string, bool, error) {
			res, err := bound[0].Call(ctx, args)
			if err != nil {
				return "", false, err
			}
			return res.Text(), res.IsError, nil
		}}).exec(t.Context(), json.RawMessage(`{}`))
	id, _ := res.Data["shell_id"].(string)
	if id == "" {
		t.Fatalf("%+v", res.Data)
	}
	if said := ended(t, cfg, id); !strings.Contains(said, `the MCP server "web" sent nothing for 1s`) || !strings.Contains(said, "It failed:") {
		t.Errorf("%s", said)
	}
}
