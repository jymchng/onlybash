package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/termtext"
)

// contextPart is one thing in the context with its estimated size.
type contextPart struct {
	name   string
	tokens int
}

// contextFacts are the single parts that /context looks up: the total alone
// does not say what to do.
type contextFacts struct {
	files   []contextPart // instruction files
	servers []contextPart // MCP servers whose tools are in every request, with the number of tools
	named   bool          // MCP tools were sent by name
	results []contextPart // tool results, the largest first
	mcp     int           // tokens of all MCP tools
}

const (
	adviceShare   = 5  // percent of the limit from which a part is worth a word
	adviceFull    = 80 // percent in use from which room runs out
	shownResults  = 10 // in /context all
	fileLineLimit = 200
)

// contextDetails looks up the parts of /context and answers with text and the
// advice, or, with all, every part.
func (m *model) contextDetails(command, text string, limit int, all bool) tea.Cmd {
	var facts contextFacts
	for i := range m.mcpStatus {
		if s := &m.mcpStatus[i]; s.State == "connected" && s.ToolLoading == "" && len(s.Tools) > 0 {
			facts.servers = append(facts.servers, contextPart{s.Name, len(s.Tools)})
		}
	}
	slices.SortFunc(facts.servers, largestFirst)
	facts.mcp, facts.named = m.partTokens("mcp_tools"), m.ctxOnDemand
	if !m.opts.RemoteServer {
		loaded, _, _, _ := m.projectInstructions(projectDir(&m.opts))
		for _, l := range loaded {
			if l.Why == "" && l.Text != "" {
				facts.files = append(facts.files, contextPart{l.File.Path(), runtime.EstimateTokens(len(l.Text))})
			}
		}
		slices.SortStableFunc(facts.files, largestFirst)
	}
	used, c, id := m.ctxUsed, m.opts.Client, m.sessionID
	look := func() tea.Msg {
		if c != nil && id != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if entries, _, err := transcriptPrompts(ctx, c, id); err == nil {
				facts.results = toolResultParts(entries)
			}
		}
		return sideAnswerMsg{at: -1, command: command, text: text + facts.text(used, limit, all)}
	}
	if c == nil {
		msg, _ := look().(sideAnswerMsg)
		m.sessionReply(command, msg.text, false)
		return nil
	}
	return look
}

func largestFirst(a, b contextPart) int { return b.tokens - a.tokens }

// partTokens is a category of the breakdown, scaled to the real total.
func (m *model) partTokens(key string) int {
	known := 0
	for _, p := range contextParts {
		known += m.ctxParts[p.key]
	}
	if known == 0 {
		return 0
	}
	return m.ctxParts[key] * m.ctxUsed / known
}

// toolResultParts names the tool results of a transcript after their calls.
func toolResultParts(entries []map[string]any) []contextPart {
	calls := map[string]string{}
	var out []contextPart
	for _, e := range entries {
		list, _ := e["tool_calls"].([]any)
		for _, v := range list {
			call, _ := v.(map[string]any)
			id, _ := call["id"].(string)
			name, _ := call["name"].(string)
			raw, _ := call["arguments"].(string)
			var args map[string]any
			_ = json.Unmarshal([]byte(raw), &args)
			for _, key := range []string{"command", "path", "url", "query"} {
				if s, _ := args[key].(string); s != "" {
					name += "(" + truncate(oneLine(s), 40) + ")"
					break
				}
			}
			calls[id] = name
		}
		if role, _ := e["role"].(string); role == "tool" {
			id, _ := e["tool_call_id"].(string)
			text, _ := e["content"].(string)
			name, _ := e["name"].(string)
			out = append(out, contextPart{termtext.Printable(firstNonEmptyStr(calls[id], name, "a tool")), runtime.EstimateTokens(len(text))})
		}
	}
	slices.SortStableFunc(out, largestFirst)
	return out
}

func (f *contextFacts) text(used, limit int, all bool) string {
	var b textBuilder
	size := func(n int) string { return humanTokens(int64(n)) + " tokens" }
	if all {
		if len(f.files) > 0 {
			b.WriteString("\n\nInstruction files")
			for _, p := range f.files {
				b.WriteString("\n" + termtext.Printable(homeShort(p.name)) + " · " + size(p.tokens))
			}
		}
		if len(f.servers) > 0 {
			about := "MCP servers with tools in every request"
			if f.named {
				about = "MCP servers, their tools loaded when one is needed"
			}
			b.WriteString("\n\n" + about + " · " + size(f.mcp))
			for _, p := range f.servers {
				b.WriteString("\n" + termtext.Printable(p.name) + " · " + plural(p.tokens, "tool", "tools"))
			}
		}
		if len(f.results) > 0 {
			b.WriteString("\n\nLargest tool results")
			for _, p := range f.results[:min(len(f.results), shownResults)] {
				b.WriteString("\n" + p.name + " · " + size(p.tokens))
			}
		}
	}
	if advice := f.advice(used, limit); len(advice) > 0 {
		b.WriteString("\n\nWhat would help")
		for _, a := range advice {
			b.WriteString("\n• " + a)
		}
	}
	if !all {
		b.WriteString("\n\n/context all lists every part")
	}
	return b.String()
}

// advice names what to do about the parts that take much of the limit.
func (f *contextFacts) advice(used, limit int) (out []string) {
	large := func(n int) bool { return n*100 >= limit*adviceShare }
	size := func(n int) string { return humanTokens(int64(n)) + " tokens" }
	if used*100 >= limit*adviceFull {
		out = append(out, "Little room is left: /compact FOCUS keeps what matters, /clear starts a new task without the old one")
	}
	if len(f.results) > 0 && large(f.results[0].tokens) {
		out = append(out, "The result of "+f.results[0].name+" takes "+size(f.results[0].tokens)+": /compact drops it. Next time ask for less, as with grep or tail, or have a subagent look")
	}
	if len(f.files) > 0 && large(f.files[0].tokens) {
		out = append(out, termtext.Printable(homeShort(f.files[0].name))+" takes "+size(f.files[0].tokens)+" of every request: keep it below "+fmt.Sprint(fileLineLimit)+" lines, and move what only some files need into a rule with paths")
	}
	if len(f.servers) > 0 && large(f.mcp) {
		out = append(out, "The tools of MCP servers take "+size(f.mcp)+" of every request, most tools: "+termtext.Printable(f.servers[0].name)+". Set \"toolLoading\": \"on-demand\" for it, or switch it off in /mcp")
	}
	return out
}

// NotesOverLimit says that the notes of auto memory for dir are larger than
// what is read of them, or "".
func NotesOverLimit(dir string) string {
	_, notes, err := config.ProjectMemory(dir)
	if err != nil || notes == nil {
		return ""
	}
	info, err := os.Stat(notes.File().Path())
	if err != nil || info.Size() <= memory.MaxNotesBytes {
		return ""
	}
	return fmt.Sprintf("The notes of auto memory are too long: %.1f KB, and only the first %d KB are read. Shorten them in /memory, or ask the agent to.",
		float64(info.Size())/1024, memory.MaxNotesBytes/1024)
}
