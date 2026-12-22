package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/model"
)

// Compaction, after Claude Code: when a conversation grows large the model
// writes a structured summary of it, and the summary replaces the
// transcript. The next request then starts from the summary instead of the
// full history. It runs on demand (/compact), automatically when the context
// reaches Config.AutoCompactTokens, and as a last resort when a provider
// rejects a request as too long.

// compactPrompt asks for the summary. Its sections follow the ones Claude
// Code's compaction summary uses, so nothing a continuation needs is lost.
const compactPrompt = `Your task is to create a detailed summary of the conversation so far. It will replace the conversation: whoever continues the work will see only this summary, so it must carry everything needed to continue without losing context.

Before the summary, think inside <analysis> tags: go through the conversation in order and note the user's explicit requests and intents, your approach, key decisions, technical concepts, file names, code, commands and their results, errors and how they were fixed, and feedback the user gave, especially corrections.

Then write the summary inside <summary> tags with these sections:

1. Primary Request and Intent: every explicit request and intent of the user, in detail.
2. Key Technical Concepts: technologies, frameworks and concepts discussed.
3. Files and Code Sections: files and code examined, changed or created, with why each matters; include full snippets where they matter.
4. Errors and fixes: each error met and how it was fixed, including user feedback on it.
5. Problem Solving: problems solved and any troubleshooting still going on.
6. All user messages: every user message that is not a tool result, verbatim or nearly so.
7. Pending Tasks: tasks explicitly asked for that are not done.
8. Current Work: exactly what was being worked on immediately before this summary, with file names and snippets.
9. Optional Next Step: the next step, only if it follows directly from the user's most recent request; quote the request to show where you left off.

Write only the analysis and the summary; call no tools.`

// continuationPreamble opens the message that replaces the transcript.
const continuationPreamble = "This session is being continued from a previous conversation that ran out of context. The summary below covers the earlier portion of the conversation.\n\n"

// continueDirective follows the summary when compaction happens in the
// middle of a run, so the model carries on with the task it was doing.
const continueDirective = "\n\nContinue the conversation from where it left off without asking the user any further questions. Continue with the last task you were asked to work on."

// CompactTrigger says why a transcript was compacted.
type CompactTrigger string

const (
	CompactManual CompactTrigger = "manual"
	CompactAuto   CompactTrigger = "auto"
	// CompactOverflow: the provider refused the request as too long.
	CompactOverflow CompactTrigger = "overflow"
)

// CompactResult reports one compaction.
type CompactResult struct {
	Trigger      CompactTrigger `json:"trigger"`
	TokensBefore int            `json:"tokens_before"`
	TokensAfter  int            `json:"tokens_after"`
	Entries      int            `json:"entries_before"`
	Summary      string         `json:"summary"`
	// Tokens is what the compaction itself used, and CostUSD what it cost;
	// nil when that is not known or a run's meter counted it.
	Tokens  int64    `json:"tokens"`
	CostUSD *float64 `json:"cost_usd,omitempty"`
}

// ErrNothingToCompact is returned for an empty transcript.
var ErrNothingToCompact = errors.New("nothing to compact yet")

// maxCompactEntryChars bounds one entry in the text the summariser reads, so
// a single huge tool output cannot crowd out the rest of the conversation.
const maxCompactEntryChars = 24_000

// Compact summarises tr with complete and replaces its entries with the
// summary. instructions, if any, steer the summary (as in `/compact focus on
// the API changes`). The transcript is saved.
func Compact(ctx context.Context, complete CompleteFunc, modelName string, tr *Transcript, trigger CompactTrigger, instructions string) (*CompactResult, error) {
	if complete == nil {
		return nil, ErrNoModel
	}
	entries := tr.Entries()
	if len(entries) == 0 || (len(entries) == 1 && strings.HasPrefix(entries[0].Content, continuationPreamble) && instructions == "") {
		return nil, ErrNothingToCompact
	}
	res := &CompactResult{Trigger: trigger, Entries: len(entries), TokensBefore: EstimateTokens(tr.Size())}

	prompt := compactPrompt
	if s := strings.TrimSpace(instructions); s != "" {
		prompt += "\n\nAdditional instructions from the user for this summary:\n" + s
	}
	conversation := renderForSummary(entries)
	resp, err := complete(ctx, model.Request{
		Model:  modelName,
		System: "You summarise conversations between a user and a coding agent so the work can continue from the summary alone.",
		Messages: []model.Message{{
			Role:    model.RoleUser,
			Content: "<conversation>\n" + conversation + "\n</conversation>\n\n" + prompt,
		}},
	})
	if err != nil {
		return nil, fmt.Errorf("compact: %w", err)
	}
	res.Tokens = promptAndReply(resp.Usage)
	if n := int(resp.Usage.InputTokens + resp.Usage.CacheRead); n > 0 {
		res.TokensBefore = n
	}
	summary := extractSummary(resp.Message.Content)
	if summary == "" {
		return nil, errors.New("compact: the model returned an empty summary")
	}
	res.Summary = summary

	content := continuationPreamble + "Summary:\n" + summary
	if trigger != CompactManual {
		content += continueDirective
	}
	if err := tr.Replace([]TranscriptEntry{{Role: model.RoleUser, Content: content, Timestamp: time.Now().UTC()}}); err != nil {
		return nil, fmt.Errorf("compact: save transcript: %w", err)
	}
	res.TokensAfter = EstimateTokens(tr.Size())
	return res, nil
}

// promptAndReply counts the tokens of one call, cached ones included.
func promptAndReply(u model.Usage) int64 { return u.InputTokens + u.OutputTokens + u.CacheRead }

// EstimateTokens approximates a token count from a byte size (about four
// bytes a token for English text and code).
func EstimateTokens(bytes int) int { return (bytes + 3) / 4 }

// renderForSummary renders entries as a readable log for the summariser,
// clipping the middle of very long entries.
func renderForSummary(entries []TranscriptEntry) string {
	var b strings.Builder
	for _, e := range entries {
		role := e.Role
		if e.ToolCallID != "" {
			role = "tool result"
			if e.Name != "" {
				role += ": " + e.Name
			}
		}
		b.WriteString("[" + role + "]\n")
		b.WriteString(clipMiddle(e.Content, maxCompactEntryChars))
		for _, c := range e.ToolCalls {
			b.WriteString(fmt.Sprintf("\n-> %s(%s)", c.Name, clipMiddle(c.Arguments, maxCompactEntryChars/4)))
		}
		b.WriteString("\n\n")
	}
	return b.String()
}

// clipMiddle keeps the head and tail of s within n bytes.
func clipMiddle(s string, n int) string {
	if len(s) <= n {
		return s
	}
	head, tail := n*2/3, n/3
	return truncateBytes(s, head) + fmt.Sprintf("\n[… %d bytes omitted …]\n", len(s)-head-tail) + s[len(s)-tail:]
}

// extractSummary returns the text inside <summary> tags, or the whole reply
// without its <analysis> block when the tags are missing.
func extractSummary(reply string) string {
	if i := strings.Index(reply, "<summary>"); i >= 0 {
		rest := reply[i+len("<summary>"):]
		if j := strings.Index(rest, "</summary>"); j >= 0 {
			rest = rest[:j]
		}
		return strings.TrimSpace(rest)
	}
	if i := strings.Index(reply, "<analysis>"); i >= 0 {
		if j := strings.Index(reply, "</analysis>"); j > i {
			reply = reply[:i] + reply[j+len("</analysis>"):]
		}
	}
	return strings.TrimSpace(reply)
}

// isContextOverflow reports whether a provider error says the request is
// longer than the model's context window.
func isContextOverflow(err error) bool {
	if err == nil {
		return false
	}
	s := strings.ToLower(err.Error())
	for _, marker := range []string{
		"context_length_exceeded", "context length", "context window",
		"prompt is too long", "maximum context", "too many tokens",
		"input is too long", "request too large",
	} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	return false
}

// contextBreakdown estimates, from their size, how the request's context
// splits into the system prompt, built-in tools, MCP tools and messages
// (for /context; providers report only the total). Sizes are cached by the
// caller: the system prompt length, transcript.MessageBytes() and the
// pre-marshalled tool schema bytes.
func contextBreakdown(systemBytes, messagesBytes, toolBytes, mcpToolBytes int) map[string]int {
	return map[string]int{
		"system_prompt": EstimateTokens(systemBytes),
		"tools":         EstimateTokens(toolBytes),
		"mcp_tools":     EstimateTokens(mcpToolBytes),
		"messages":      EstimateTokens(messagesBytes),
	}
}
