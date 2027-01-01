package runtime

// Warm compaction and kept messages (PRD-057). A warm compaction asks for the
// summary at the end of the request the turn was about to send, so all but
// the newest messages are read from the provider's prompt cache.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/telemetry"
)

// warmDirective ends the prompt of a warm compaction: the request offers the
// tools (leaving them out would change the cached prefix), but runs none.
const warmDirective = "\n\nNo tool will run: a tool call in this reply is ignored. Reply with text only, with the summary inside <summary> tags."

// turnRequest is the request for the run's next turn. A warm compaction
// starts from the same one, so that both have the same prefix.
func (e *EngineImpl) turnRequest(cfg *Config, st *runState, system string) model.Request {
	return model.Request{
		// The agent's own model: /model and PATCH /v1/agents switch it,
		// and a provider client is shared by every agent on it.
		Model:       agentModel(cfg),
		System:      system,
		Messages:    st.withFirst(e.requestMessages(cfg, st, e.now(cfg))),
		Tools:       st.tools.schemas(),
		MaxTokens:   outputCap(cfg, e.maxTokensPerTurn),
		Temperature: e.temperature,
		Cache:       promptCache(cfg),
		Effort:      taskEffort(cfg),
		EffortCap:   effortLimit(cfg, agentModel(cfg)),
		NoThinking:  noThinking(cfg),

		ThinkingSummary: cfg.ThinkingSummary,
	}
}

// noThinking is what the conversation says (task metadata "thinking", on or
// off), else the settings.
func noThinking(cfg *Config) bool {
	if cfg.Task != nil {
		switch cfg.Task.Metadata["thinking"] {
		case "off":
			return true
		case "on":
			return false
		}
	}
	return cfg.NoThinking
}

// warmRequest is the turn's request when compacting with it is likely to be
// read from the cache, else nil: a cold one would bill the whole unclipped
// conversation.
func (e *EngineImpl) warmRequest(st *runState, trigger CompactTrigger) *model.Request {
	cfg := st.cfg
	if !cfg.CompactWarm || trigger != CompactAuto || cfg.PromptCache.Disabled {
		return nil
	}
	now := e.now(cfg)
	if !cacheWarm(st.tr.Entries(), cfg.PromptCache.TTL, now) {
		return nil
	}
	system := e.systemPrompt(cfg, st, now)
	if limit := effectiveMaxInputBytes(st.exec); limit > 0 && len(system)+len(st.first) > limit {
		return nil // the turn prunes its transcript first
	}
	req := e.turnRequest(cfg, st, system)
	return &req
}

// cacheWarm reports whether the last reply is recent enough for the provider
// to still have its prompt cached.
func cacheWarm(entries []TranscriptEntry, ttl string, now time.Time) bool {
	life := CacheLife(ttl)
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Role == model.RoleAssistant {
			return now.Sub(entries[i].Timestamp) < life
		}
	}
	return false
}

// warmSummary asks for the summary at the end of req. Tool calls in the reply
// are ignored. The reply must have a whole <summary>: a model that goes on
// with the task instead writes text too, and that must not replace the
// conversation.
func warmSummary(ctx context.Context, complete CompleteFunc, req model.Request, prompt string, res *CompactResult) (string, error) {
	req.Messages = append(req.Messages, model.Message{Role: model.RoleUser, Content: prompt + warmDirective})
	resp, err := complete(ctx, req)
	if err != nil {
		return "", err
	}
	if resp == nil {
		return "", errors.New("no reply")
	}
	res.count(resp.Usage)
	text := resp.Message.Content
	if resp.StopReason == model.StopMaxTokens {
		return "", errors.New("the summary was cut off by the output limit")
	}
	if i := strings.Index(text, "<summary>"); i < 0 || !strings.Contains(text[i:], "</summary>") {
		return "", errors.New("the reply has no summary")
	}
	if text = extractSummary(text); text == "" {
		return "", errors.New("the model returned an empty summary")
	}
	return text, nil
}

// keepTokens is the KeepTokens that applies: at most half the threshold, so
// that a compaction cannot bring about the next one.
func (o CompactOptions) keepTokens() int {
	if o.Trigger == CompactOverflow {
		return 0 // it needs the room
	}
	if o.AutoCompactTokens > 0 {
		return min(o.KeepTokens, o.AutoCompactTokens/2)
	}
	return o.KeepTokens
}

// keepFrom is the index of the first entry to keep within about tokens: a
// user or assistant entry with no tool result after it whose call is before
// it. It is len(entries) when nothing fits.
func keepFrom(entries []TranscriptEntry, tokens int) int {
	from, size := len(entries), 0
	for from > 0 {
		size += len(encodeEntry(entries[from-1])) + len(transcriptComma) + imageBytes(entries[from-1:from])
		if EstimateTokens(size) > tokens {
			break
		}
		from--
	}
	calls := map[string]bool{}
	for i := from; i < len(entries); i++ {
		for _, c := range entries[i].ToolCalls {
			calls[c.ID] = true
		}
		if entries[i].Role == model.RoleTool && !calls[entries[i].ToolCallID] {
			from = i + 1
			clear(calls)
		}
	}
	return from
}

// encodedSize is Transcript.Size for entries.
func encodedSize(entries []TranscriptEntry) int {
	t := &Transcript{}
	t.resetCacheLocked(entries)
	return t.computeSizeLocked()
}

// autoCompactDue reports whether the context has reached the threshold and,
// after a failed attempt, has grown enough to try again.
func (st *runState) autoCompactDue() bool {
	th := st.cfg.AutoCompactTokens
	return th > 0 && st.contextTokens >= max(th, st.compactRetryAt)
}

// compactRun compacts the run's transcript and reports it as events. focus is
// what a person wrote after /compact.
func (e *EngineImpl) compactRun(ctx context.Context, st *runState, trigger CompactTrigger, focus string) error {
	cfg := st.cfg
	if err := st.refilled(trigger); err != nil {
		return err
	}
	e.emit(cfg, "context.compacting", map[string]any{"trigger": string(trigger), "context_tokens": st.contextTokens})
	var used model.Usage
	var cost float64
	calls, priced := 0, true
	complete := func(ctx context.Context, req model.Request) (*model.Response, error) {
		sentAt := e.now(cfg)
		if calls++; calls > 1 {
			// The first attempt may have used up the budget.
			if err := budgetBreach(st.meter, sentAt); err != nil {
				return nil, err
			}
		}
		resp, err := cfg.complete(ctx, req)
		if err == nil && resp != nil {
			p := st.spending.price(cfg, req.Model)
			priced = priced && p.HasPrice()
			cost += model.UsageCost(resp.Usage, p.At(sentAt))
			used.InputTokens += resp.Usage.InputTokens
			used.CacheRead += resp.Usage.CacheRead
		}
		return resp, err
	}
	var running []string
	if cfg.Session != nil {
		running = cfg.Shells.StillRunning(cfg.Session.ID)
	}
	began, before := e.now(cfg), st.contextTokens
	res, err := CompactWith(telemetry.For(ctx, "compact"), complete, agentModel(cfg), st.tr, CompactOptions{
		Trigger:           trigger,
		Instructions:      focus,
		KeepTokens:        cfg.CompactKeepTokens,
		AutoCompactTokens: cfg.AutoCompactTokens,
		FixedTokens:       max(0, st.contextTokens-EstimateTokens(st.tr.Size()+st.tr.ImageBytes())),
		Memory:            st.memory,
		Running:           running,
		Folder:            cfg.Workspace,
		warm:              e.warmRequest(st, trigger),
		Hooks: &CompactHooks{Hooks: cfg.Hooks, WS: st.ws, Agent: isSubagent(cfg),
			Request: func(event string) hooks.Request { return e.hookRequest(cfg, event) },
			Emit:    func(kind string, data map[string]any) { e.emit(cfg, kind, data) }},
	})
	if err != nil {
		cfg.Telemetry.Compacted(true, true, e.now(cfg).Sub(began), before, 0)
		if trigger == CompactAuto {
			// Each attempt is paid for: wait until there is more to gain.
			st.compactRetryAt = st.contextTokens + max(1, cfg.AutoCompactTokens/10)
		}
		e.emit(cfg, "context.compact_failed", map[string]any{"trigger": string(trigger), "error": err.Error()})
		return err
	}
	st.compactRetryAt, st.compactedAt = 0, st.turn
	st.notes = nil // given again: the entries have moved
	if cfg.OutputStyle != nil {
		st.setStyle(cfg.OutputStyle) // the cache starts anew, and the notice may be gone
	}
	st.contextTokens = res.TokensAfter
	data := map[string]any{
		"trigger":            string(trigger),
		"tokens_before":      res.TokensBefore,
		"tokens_after":       res.TokensAfter,
		"autocompact_tokens": cfg.AutoCompactTokens,
		"method":             "text",
		"input_tokens":       used.InputTokens,
		"cached_tokens":      used.CacheRead,
		"kept_entries":       res.KeptEntries,
	}
	if res.warm {
		data["method"] = "warm"
	}
	if priced {
		data["cost_usd"] = cost
	}
	e.emit(cfg, "context.compacted", data)
	cfg.Telemetry.Compacted(true, false, e.now(cfg).Sub(began), res.TokensBefore, res.TokensAfter)
	return nil
}
