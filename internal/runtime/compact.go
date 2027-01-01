package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/lazyregexp"
	"github.com/jymchng/onlybash/internal/memory"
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

// answerDirective follows it when the user's newest prompt has no answer yet
// and stays after the summary.
const answerDirective = "\n\nThe user's message after this summary is new: nothing was done for it yet. Answer it, or carry it out."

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
	// Memory is the instruction files; what they say about summaries counts
	// for every one (compact_section.go).
	Memory []memory.Loaded
	// Running are lines about what still runs in the background.
	Running []string
	// Folder is where the conversation works; files that changed there are
	// named after the summary. "" names none.
	Folder string
	// KeepTokens keeps about this many tokens of the newest entries word for
	// word after the summary; 0 keeps none. An overflow compaction ignores it.
	KeepTokens int
	// AutoCompactTokens is the automatic threshold, which limits KeepTokens
	// to half of it; 0 is no limit.
	AutoCompactTokens int
	// FixedTokens is what of that window the instructions and the tools take.
	FixedTokens int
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

// maxSummaryChars is the same for an earlier summary: as long as one can be.
const maxSummaryChars = 4 * summaryTokens

// newPrompt reports whether the last entry is a prompt that a run compacts
// before the first answer to it. It stays word for word, unless it is what
// takes the room.
func (o *CompactOptions) newPrompt(entries []TranscriptEntry) bool {
	n := len(entries) - 1
	if o.Trigger == CompactManual || o.Part != "" || n < 1 || entries[n].Role != model.RoleUser || n == 1 && IsSummary(entries[0].Content) {
		return false
	}
	return encodedSize(entries[n:])+imageBytes(entries[n:]) < (encodedSize(entries[:n])+imageBytes(entries[:n]))/2
}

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
	unanswered := to == len(entries) && opts.newPrompt(entries)
	if unanswered {
		to--
	}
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
	if s := compactSection(opts.Memory); s != "" {
		prompt += "\n\nWhat the user's instruction files say about summaries:\n" + s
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
	var stays []carried
	var changed []string
	if opts.Part == "" {
		changed = changedFiles(older, opts.Folder)
		stays = fitCarried(carriedFrom(older), opts.carriedRoom(sizeBefore))
		if fillsConversation(stays, sizeBefore) {
			return nil, notSmaller(stays)
		}
		prompt += carriedNote(stays)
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
	content, marks := withCarried(content, stays, changed, opts.Running)
	switch {
	case unanswered:
		content += answerDirective
	case opts.Trigger != CompactManual:
		content += continueDirective
	}
	compacted := append(append([]TranscriptEntry{}, entries[:from]...), TranscriptEntry{Role: model.RoleUser, Content: content, Carried: marks, Timestamp: time.Now().UTC()})
	compacted = append(compacted, kept...)
	if encodedSize(compacted)+imageBytes(compacted) >= sizeBefore {
		return nil, notSmaller(stays)
	}
	if err := keepSummarized(tr, &compacted[from], older, opts.Part == ""); err != nil {
		if opts.Part != "" {
			return nil, err
		}
		slog.Warn("/rewind will not go back before this summary", "err", err)
	}
	if err := tr.Replace(compacted); err != nil {
		return nil, errs.Errorf("compact: save transcript: %w", err)
	}
	forgetTurnNotes(tr)
	opts.Hooks.done(ctx, opts.Trigger, summary)
	opts.Hooks.reloaded(ctx, opts.Memory)
	if add := opts.Hooks.after(ctx); add != "" {
		compacted[from].Content += add
		if err := tr.Replace(compacted); err != nil {
			return nil, errs.Errorf("compact: save transcript: %w", err)
		}
	}
	res.TokensAfter = EstimateTokens(tr.Size() + tr.ImageBytes())
	return res, nil
}

// summaryTokens is the room for one summary with its draft, and for what a
// model thinks before it.
const summaryTokens = 20_000

// shorterDirective is added to the prompt after a reply that did not fit.
const shorterDirective = "\n\nYour last reply to this was cut off at the output limit. Write no <analysis> this time: begin with <summary>, stay under %d words in all, and keep to what is needed to go on. The user's requests and rules come first."

// textSummary asks for the summary in a request of its own, with the
// conversation as clipped text. A reply that was cut off is asked for once
// more, shorter: the end of a summary is where the pending work stands.
func textSummary(ctx context.Context, complete CompleteFunc, modelName string, entries []TranscriptEntry, prompt string, res *CompactResult) (string, error) {
	conversation := renderForSummary(entries)
	room, shorter, begun := summaryTokens, "", ""
	for try := 1; ; {
		resp, err := complete(ctx, model.Request{
			Model:     modelName,
			MaxTokens: room,
			System:    "You summarise conversations between a user and a coding agent so the work can continue from the summary alone.",
			Messages: []model.Message{{
				Role:    model.RoleUser,
				Content: "<conversation>\n" + conversation + "\n</conversation>\n\n" + prompt + shorter,
			}},
		})
		if err != nil {
			if n, ok := model.OutputLimitFrom(err, room); ok && ctx.Err() == nil {
				room = n.Tokens
				continue
			}
			if try == 4 || !model.IsContextOverflow(err) || ctx.Err() != nil {
				return "", errs.Errorf("compact: %w", err)
			}
			try++
			conversation = clipMiddle(conversation, len(conversation)/2) // too long even for this
			continue
		}
		res.count(resp.Usage)
		summary := extractSummary(resp.Message.Content)
		cut := resp.StopReason == model.StopMaxTokens && !strings.Contains(resp.Message.Content, "</summary>")
		switch {
		case !cut && summary == "":
			return "", errors.New("compact: the model returned an empty summary")
		case !cut:
			return summary, nil
		case shorter == "":
			begun, shorter = summary, fmt.Sprintf(shorterDirective, room/4)
		case summary != "" || begun != "":
			if summary == "" {
				summary = begun
			}
			return summary + "\n\n[The summary was cut off here at the output limit.]", nil
		default:
			return "", errors.New("compact: the summary was cut off by the output limit")
		}
	}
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
		room := maxCompactEntryChars
		if IsSummary(e.Content) {
			room = maxSummaryChars // all that is left of what came before
		}
		b.WriteString(clipMiddle(strings.TrimPrefix(withoutCarried(&e), planReminder+"\n\n"), room))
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

// afterDraft finds the summary that follows the draft: both may quote the tags.
var afterDraft = lazyregexp.New(`</analysis>\s*<summary>`)

// extractSummary returns the text inside <summary> tags, or the whole reply
// without its <analysis> block when the tags are missing. It is empty for a
// reply that ends in its draft.
func extractSummary(reply string) string {
	const begin, end = "<summary>", "</summary>"
	from := strings.Index(reply, begin)
	if m := afterDraft.FindStringSubmatch(reply); m != nil {
		from = strings.Index(reply, m[0]) + len(m[0]) - len(begin)
	}
	draft := strings.Index(reply, "<analysis>")
	if draft >= 0 && !strings.Contains(reply[draft:], "</analysis>") && (from < 0 || draft < from && !strings.Contains(reply, end)) {
		return ""
	}
	if from >= 0 {
		rest := reply[from+len(begin):]
		if j := strings.LastIndex(rest, end); j >= 0 {
			rest = rest[:j]
		}
		return strings.TrimSpace(rest)
	}
	if draft >= 0 {
		j := strings.Index(reply, "</analysis>")
		reply = reply[:draft] + reply[max(j, draft)+len("</analysis>"):]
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
