package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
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

// IsSummary reports whether a transcript entry's text is the summary that
// took the place of earlier entries.
func IsSummary(content string) bool {
	return strings.HasPrefix(content, continuationPreamble) || IsPartSummary(content)
}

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
	// KeptEntries is how many recent entries follow the summary unchanged.
	KeptEntries int `json:"kept_entries,omitempty"`
	// HookMessages is what its hooks had to say to the person.
	HookMessages []string `json:"hook_messages,omitempty"`
	// warm is set when the summary came from the warm request (PRD-057).
	warm bool
}

// CompactOptions say how to compact a transcript.
type CompactOptions struct {
	Trigger CompactTrigger
	// Instructions, if any, steer the summary (as in `/compact focus on the
	// API changes`).
	Instructions string
	// KeepTokens keeps about this many tokens of the newest entries word for
	// word after the summary; 0 keeps none. An overflow compaction ignores it.
	KeepTokens int
	// AutoCompactTokens is the automatic threshold, which limits KeepTokens
	// to half of it; 0 is no limit.
	AutoCompactTokens int
	// warm, when set, is the request the turn was about to send. The summary
	// is asked for at its end, so the provider's prompt cache covers it.
	warm *model.Request
	// Part and At summarize only a part, whatever KeepTokens says.
	Part CompactPart
	At   int
	// Hooks are run before and after; nil runs none.
	Hooks *CompactHooks
}

// ErrNothingToCompact is returned for an empty transcript.
var ErrNothingToCompact = errors.New("nothing to compact yet")

// ErrNotSmaller is returned when the summary would not shrink the transcript,
// which is then left as it was.
var ErrNotSmaller = errors.New("the summary is not smaller than the conversation")

// CompactUsage is what a compaction that failed had already used.
type CompactUsage struct {
	Tokens int64 `json:"tokens"`
	// CostUSD is nil when the price is not known.
	CostUSD *float64 `json:"cost_usd,omitempty"`
}

// CompactError is a compaction that failed after the model had replied, so
// that it still has to be paid for. It reads as, and unwraps to, Err.
type CompactError struct {
	Err   error
	Usage CompactUsage
}

func (e *CompactError) Error() string { return e.Err.Error() }

func (e *CompactError) Unwrap() error { return e.Err }

// maxCompactEntryChars bounds one entry in the text the summariser reads, so
// a single huge tool output cannot crowd out the rest of the conversation.
const maxCompactEntryChars = 24_000

// Compact summarises tr with complete and replaces its entries with the
// summary. The transcript is saved.
func Compact(ctx context.Context, complete CompleteFunc, modelName string, tr *Transcript, trigger CompactTrigger, instructions string) (*CompactResult, error) {
	return CompactWith(ctx, complete, modelName, tr, CompactOptions{Trigger: trigger, Instructions: instructions})
}

// CompactWith is Compact with every option. A failure after a reply is a
// *CompactError.
func CompactWith(ctx context.Context, complete CompleteFunc, modelName string, tr *Transcript, opts CompactOptions) (_ *CompactResult, err error) {
	if complete == nil {
		return nil, ErrNoModel
	}
	entries := tr.Entries()
	from, to := opts.bounds(entries)
	kept, older := entries[to:], entries[from:to]
	if len(older) == 0 || (len(older) == 1 && IsSummary(older[0].Content) && opts.Instructions == "") {
		return nil, ErrNothingToCompact
	}
	fromHook, err := opts.Hooks.before(ctx, opts.Trigger, opts.Instructions)
	if err != nil {
		return nil, err
	}
	sizeBefore := tr.Size() + imageBytes(entries)
	res := &CompactResult{Trigger: opts.Trigger, Entries: len(entries), TokensBefore: EstimateTokens(sizeBefore), KeptEntries: from + len(kept)}
	defer func() {
		if err != nil && res.Tokens > 0 {
			err = &CompactError{Err: err, Usage: CompactUsage{Tokens: res.Tokens}}
		}
	}()

	prompt := compactPrompt
	if s := strings.TrimSpace(opts.Instructions); s != "" {
		prompt += "\n\nAdditional instructions from the user for this summary:\n" + s
	}
	if fromHook != "" {
		prompt += "\n\nAdditional instructions for this summary, from a PreCompact hook the user configured:\n" + fromHook
	}
	toRead := entries
	switch n := len(kept); {
	case opts.Part != "":
		prompt += opts.partNote(from, n)
		toRead = older
	case n == 1:
		prompt += "\n\nThe last message of the conversation stays in place after the summary, word for word; do not repeat it."
	case n > 1:
		prompt += fmt.Sprintf("\n\nThe last %d messages of the conversation stay in place after the summary, word for word; do not repeat them.", n)
	}
	summary := ""
	if opts.warm != nil {
		summary, err = warmSummary(ctx, complete, *opts.warm, prompt, res)
		if err != nil && (ctx.Err() != nil || errors.Is(err, context.Canceled)) {
			return nil, errs.Errorf("compact: %w", err)
		}
		res.warm = err == nil
	}
	if !res.warm {
		// Also after a warm request that failed, whatever the reason.
		if summary, err = textSummary(ctx, complete, modelName, toRead, prompt, res); err != nil {
			return nil, err
		}
	}
	res.Summary = summary

	content := continuationPreamble
	if opts.Part != "" {
		content = partPreamble + "The messages themselves are in " + summarizedPath(tr) + ".\n\n"
	}
	content += "Summary:\n" + summary
	if opts.Trigger != CompactManual {
		content += continueDirective
	}
	compacted := append(append([]TranscriptEntry{}, entries[:from]...), TranscriptEntry{Role: model.RoleUser, Content: content, Timestamp: time.Now().UTC()})
	compacted = append(compacted, kept...)
	if encodedSize(compacted)+imageBytes(compacted) >= sizeBefore {
		return nil, errs.Errorf("compact: %w", ErrNotSmaller)
	}
	if opts.Part != "" {
		if err := keepSummarized(tr, content, older); err != nil {
			return nil, err
		}
	}
	if err := tr.Replace(compacted); err != nil {
		return nil, errs.Errorf("compact: save transcript: %w", err)
	}
	// The entries have moved: no turn-context block given before applies.
	if p := turnNotesPath(tr); p != "" {
		_ = os.Remove(p)
	}
	opts.Hooks.done(ctx, opts.Trigger, summary)
	if add := opts.Hooks.after(ctx); add != "" {
		compacted[from].Content += add
		if err := tr.Replace(compacted); err != nil {
			return nil, errs.Errorf("compact: save transcript: %w", err)
		}
	}
	res.TokensAfter = EstimateTokens(tr.Size() + tr.ImageBytes())
	return res, nil
}

// textSummary asks for the summary in a request of its own, with the
// conversation as clipped text.
func textSummary(ctx context.Context, complete CompleteFunc, modelName string, entries []TranscriptEntry, prompt string, res *CompactResult) (string, error) {
	conversation := renderForSummary(entries)
	var resp *model.Response
	for try := 1; ; try++ {
		var err error
		resp, err = complete(ctx, model.Request{
			Model:  modelName,
			System: "You summarise conversations between a user and a coding agent so the work can continue from the summary alone.",
			Messages: []model.Message{{
				Role:    model.RoleUser,
				Content: "<conversation>\n" + conversation + "\n</conversation>\n\n" + prompt,
			}},
		})
		if err == nil {
			break
		}
		if try == 4 || !model.IsContextOverflow(err) || ctx.Err() != nil {
			return "", errs.Errorf("compact: %w", err)
		}
		conversation = clipMiddle(conversation, len(conversation)/2) // too long even for this
	}
	res.count(resp.Usage)
	summary := extractSummary(resp.Message.Content)
	if summary == "" {
		return "", errors.New("compact: the model returned an empty summary")
	}
	return summary, nil
}

// count adds one call's usage; its prompt is the size of the conversation.
func (r *CompactResult) count(u model.Usage) {
	r.Tokens += promptAndReply(u)
	if n := int(promptAndReply(u) - u.OutputTokens); n > 0 {
		r.TokensBefore = n
	}
}

// promptAndReply counts the tokens of one call, with those read from the cache
// and those written to it: providers leave both out of the input tokens.
func promptAndReply(u model.Usage) int64 {
	return u.InputTokens + u.OutputTokens + u.CacheRead + u.CacheWrite
}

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
