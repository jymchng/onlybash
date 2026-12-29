package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/i18n"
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
	largestFirst(facts.servers)
	facts.mcp, facts.named = m.partTokens("mcp_tools"), m.ctxOnDemand
	if !m.opts.RemoteServer {
		loaded, _, _, _ := m.projectInstructions(projectDir(&m.opts))
		for _, l := range loaded {
			if l.Why == "" && l.Text != "" {
				facts.files = append(facts.files, contextPart{l.File.Path(), runtime.EstimateTokens(len(l.Text))})
			}
		}
		largestFirst(facts.files)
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

func largestFirst(l []contextPart) {
	sort.SliceStable(l, func(i, j int) bool { return l[i].tokens > l[j].tokens })
}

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
			out = append(out, contextPart{termtext.Printable(firstNonEmptyStr(calls[id], name, i18n.T("a tool"))), runtime.EstimateTokens(len(text))})
		}
	}
	largestFirst(out)
	return out
}

func (f *contextFacts) text(used, limit int, all bool) string {
	var b textBuilder
	size := func(n int) string { return i18n.F("%s tokens", humanTokens(int64(n))) }
	if all {
		if len(f.files) > 0 {
			b.WriteString("\n\n" + i18n.T("Instruction files"))
			for _, p := range f.files {
				b.WriteString("\n" + termtext.Printable(homeShort(p.name)) + " · " + size(p.tokens))
			}
		}
		if len(f.servers) > 0 {
			about := i18n.T("MCP servers with tools in every request")
			if f.named {
				about = i18n.T("MCP servers, their tools loaded when one is needed")
			}
			b.WriteString("\n\n" + about + " · " + size(f.mcp))
			for _, p := range f.servers {
				b.WriteString("\n" + termtext.Printable(p.name) + " · " + i18n.N(p.tokens, "%d tool", "%d tools"))
			}
		}
		if len(f.results) > 0 {
			b.WriteString("\n\n" + i18n.T("Largest tool results"))
			for _, p := range f.results[:min(len(f.results), shownResults)] {
				b.WriteString("\n" + p.name + " · " + size(p.tokens))
			}
		}
	}
	if advice := f.advice(used, limit); len(advice) > 0 {
		b.WriteString("\n\n" + i18n.T("What would help"))
		for _, a := range advice {
			b.WriteString("\n• " + a)
		}
	}
	if !all {
		b.WriteString("\n\n" + i18n.T("/context all lists every part"))
	}
	return b.String()
}

// advice names what to do about the parts that take much of the limit.
func (f *contextFacts) advice(used, limit int) (out []string) {
	large := func(n int) bool { return n*100 >= limit*adviceShare }
	size := func(n int) string { return i18n.F("%s tokens", humanTokens(int64(n))) }
	if used*100 >= limit*adviceFull {
		out = append(out, i18n.T("Little room is left: /compact FOCUS keeps what matters, /clear starts a new task without the old one"))
	}
	if len(f.results) > 0 && large(f.results[0].tokens) {
		out = append(out, i18n.F("The result of %s takes %s: /compact drops it. Next time ask for less, as with grep or tail, or have a subagent look", f.results[0].name, size(f.results[0].tokens)))
	}
	if len(f.files) > 0 && large(f.files[0].tokens) {
		out = append(out, i18n.F("%s takes %s of every request: keep it below %d lines, and move what only some files need into a rule with paths", termtext.Printable(homeShort(f.files[0].name)), size(f.files[0].tokens), fileLineLimit))
	}
	if len(f.servers) > 0 && large(f.mcp) {
		out = append(out, i18n.F("The tools of MCP servers take %s of every request, most tools: %s. Set \"toolLoading\": \"on-demand\" for it, or switch it off in /mcp", size(f.mcp), termtext.Printable(f.servers[0].name)))
	}
	return out
}

// NotesOverLimit says that the index of auto memory for dir is longer than
// what is read of it, or "".
func NotesOverLimit(dir string) string {
	_, notes, err := config.ProjectMemory(dir)
	if err != nil || notes == nil {
		return ""
	}
	text, _, err := notes.Read()
	problem, over := memory.IndexSize(text)
	if err != nil || !over {
		return ""
	}
	return i18n.F("The index of auto memory, MEMORY.md, is too long: %s. Shorten it in /memory, or ask the agent to.", problem)
}
