package runtime

// How MCP tools are loaded when neither their server's settings nor the tools
// say it (Claude Code's ENABLE_TOOL_SEARCH), and what the model hears of the
// servers that did not connect.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/mcp"
	"github.com/jymchng/onlybash/internal/model"
)

const (
	// deferPercent of the context window is what the schemas may take with
	// auto before the tools are loaded on demand.
	deferPercent = 10
	// usualWindow stands for a context window nobody knows.
	usualWindow = 200_000
	// deferredFile beside the transcript says that a conversation's tools are
	// loaded on demand. They stay so, or its next request would not start as
	// the last one did, and the provider would read all of it again.
	deferredFile = "mcp-on-demand"
)

// deferAbove reads ENABLE_TOOL_SEARCH: the share of the context window in
// percent from which tools are loaded on demand, 0 (always) unless it says
// something else. off is never.
func deferAbove() (percent int, off bool) {
	switch v := strings.ToLower(envvar.Get("ENABLE_TOOL_SEARCH")); v {
	case "false", "0", "no", "off":
		return 0, true
	case "auto":
		return deferPercent, false
	default:
		share, ok := strings.CutPrefix(v, "auto:")
		if n, err := strconv.Atoi(share); ok && err == nil && n >= 0 && n <= 100 {
			return n, false
		}
	}
	return 0, false
}

// deferMCP decides for the tools that leave it open, all of them alike.
func (e *EngineImpl) deferMCP(cfg *Config, tr *Transcript) {
	percent, off := deferAbove()
	// Who takes the way to them away wants the tools as they are.
	if off || cfg.Rules.removes(mcpToolName) != "" || cfg.Rules.removes("ToolSearch") != "" {
		return
	}
	bytes := 0
	for i := range cfg.ExternalTools {
		if x := &cfg.ExternalTools[i]; x.MayDefer && mcpOffered(cfg, x.Schema.Name) {
			b, _ := json.Marshal(x.Schema)
			bytes += len(b)
		}
	}
	if bytes == 0 {
		return
	}
	mark := ""
	if tr != nil && tr.Path() != "" {
		mark = filepath.Join(filepath.Dir(tr.Path()), deferredFile)
	}
	if _, err := os.Stat(mark); err != nil {
		window := cfg.ContextWindow
		if window <= 0 {
			window = usualWindow
		}
		if EstimateTokens(bytes)*100 < window*percent {
			return
		}
		if mark != "" && os.MkdirAll(filepath.Dir(mark), 0o700) == nil {
			_ = os.WriteFile(mark, nil, 0o600)
		}
	}
	for i := range cfg.ExternalTools {
		if x := &cfg.ExternalTools[i]; x.MayDefer {
			x.OnDemand = true
		}
	}
}

// MCPServer is a configured MCP server of a run.
type MCPServer struct {
	Name string // safe for a prompt
	// Missing is why it did not connect, in OnlyBash's words; "" if it did.
	Missing string
	// Starting is set while the run goes on without it for now.
	Starting bool
	// LeftOut are its tools that no model gets, by names safe for a prompt.
	LeftOut []string
}

// leftOutShown is how many tools of a server are named that a model does not
// get.
const leftOutShown = 20

// leftOut names the tools of a server that this run's model does not get.
func leftOut(cfg *Config, s *MCPServer) string {
	names := slices.Clone(s.LeftOut)
	for i := range cfg.ExternalTools {
		if x := &cfg.ExternalTools[i]; !x.OnDemand && mcp.SafeName(x.Server) == s.Name && model.LeavesOut(cfg.Provider, &x.Schema) {
			names = append(names, mcp.SafeName(x.Tool))
		}
	}
	slices.Sort(names)
	if more := len(names) - leftOutShown; more > 0 {
		names = append(names[:leftOutShown], fmt.Sprintf("%d more", more))
	}
	return strings.Join(names, ", ")
}

// MCPNow is what Config has of MCP servers, read again.
type MCPNow struct {
	Tools   []ExternalTool
	Live    []*mcp.Live
	Servers []MCPServer
	Arrived func() bool
}

func (cfg *Config) takeMCP(now MCPNow) {
	cfg.ExternalTools, cfg.HookTools, cfg.MCP, cfg.MCPArrived = now.Tools, now.Tools, now.Live, now.Arrived
	if now.Servers != nil {
		cfg.MCPServers = now.Servers
	}
}

func missingServers(cfg *Config) string {
	var b calls.Builder
	for _, s := range cfg.MCPServers {
		if s.Missing != "" {
			b.WriteString("; not connected: " + s.Name + ", " + s.Missing)
		} else if s.Starting {
			b.WriteString("; still starting: " + s.Name)
		}
	}
	return b.String()
}

// servers are the lines about MCP servers for the message at index last: one
// for each that failed, and for one that failed before and is there again, and
// one for the tools that the model does not get. What an earlier message still
// says is not said twice.
func (n *turnNotes) servers(tr *Transcript, last int, cfg *Config) string {
	var b calls.Builder
	for i := range cfg.MCPServers {
		s := &cfg.MCPServers[i]
		about := "MCP server " + s.Name + " is "
		said := n.lastLine(tr, last, about)
		line := about + "connected again."
		if strings.Contains(said, "still starting") {
			line = about + "connected."
		} else if said == about+"connected." {
			line = said
		}
		if s.Missing != "" {
			line = about + "not connected: " + s.Missing + ". Its tools are missing. If the task needs them, tell the user, who finds more in /mcp."
		}
		if s.Starting {
			line = about + "still starting. Its tools come as soon as it is there. If the task needs them, do other work first or wait with sleep 5, and look again."
		}
		if line != said && (said != "" || s.Missing != "" || s.Starting) {
			b.WriteString(line + "\n")
		}
		if s.Missing != "" || s.Starting {
			continue
		}
		about = "Tools of MCP server " + s.Name + " that you do not get"
		said, line = n.lastLine(tr, last, about), about+": none any more."
		if names := leftOut(cfg, s); names != "" {
			line = about + ", because the server describes them in a way that your API does not accept: " + names + ". If the user asks for one, say so; /mcp shows the reason."
		}
		if line != said && (said != "" || !strings.HasSuffix(line, ": none any more.")) {
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}

// lastLine is the last line that starts with about in the notes the model still
// has before index last.
func (n *turnNotes) lastLine(tr *Transcript, last int, about string) (said string) {
	for _, note := range n.notes {
		if at, role, ok := tr.entryStamp(note.Index); !ok || note.Index >= last || !at.Equal(note.At) || role != note.Role {
			continue
		}
		for _, line := range strings.Split(note.Text, "\n") {
			if strings.HasPrefix(line, about) {
				said = line
			}
		}
	}
	return said
}
