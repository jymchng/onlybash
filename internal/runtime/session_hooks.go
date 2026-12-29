package runtime

// Hooks about the session itself (card #263), after Claude Code's
// documentation: SessionStart gives the model context when a conversation
// starts, is resumed, cleared, forked or compacted; PreCompact steers or
// stops a compaction. SessionEnd and Notification happen between runs
// (internal/server/session_hooks.go). Who may run is decided where it is for
// every hook: cfg.Hooks holds only what a person approved.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
)

// Sources of a SessionStart.
const (
	StartStartup = "startup"
	StartResume  = "resume"
	StartClear   = "clear"
	StartCompact = "compact"
	StartFork    = "fork"
)

// Triggers of the Setup hooks (--init, --maintenance).
const (
	SetupInit        = "init"
	SetupMaintenance = "maintenance"
)

// setup runs the Setup hooks. As in Claude Code they decide nothing, and
// what they say goes nowhere but into the events.
func (e *EngineImpl) setup(ctx context.Context, cfg *Config) {
	if cfg.Setup == "" || cfg.Hooks == nil || !cfg.Hooks.Matches(hooks.Setup, cfg.Setup, nil) {
		return
	}
	req := e.hookRequest(cfg, hooks.Setup)
	req.Kind = cfg.Setup
	e.runHooks(ctx, cfg, req)
}

// folderChanged runs the CwdChanged hooks with the first prompt after /cd.
func (e *EngineImpl) folderChanged(ctx context.Context, cfg *Config) {
	if cfg.MovedFrom == "" || cfg.Hooks == nil {
		return
	}
	if h, ok := cfg.Hooks.(interface{ LeaveFolder() }); ok {
		h.LeaveFolder()
	}
	if !cfg.Hooks.Matches(hooks.CwdChanged, "", nil) {
		return
	}
	req := e.hookRequest(cfg, hooks.CwdChanged)
	req.More = map[string]any{"old_cwd": cfg.MovedFrom, "new_cwd": cfg.Workspace}
	if out := e.runHooks(ctx, cfg, req); out.Watch != nil && cfg.WatchPaths != nil {
		cfg.WatchPaths(*out.Watch)
	}
}

// ErrCompactBlocked is a compaction a PreCompact hook stopped.
var ErrCompactBlocked = errors.New("a PreCompact hook stopped the compaction")

// sessionStart runs the SessionStart hooks before a conversation's prompt and
// returns the text to add to it.
func (e *EngineImpl) sessionStart(ctx context.Context, cfg *Config, st *runState) string {
	if cfg.SessionStart == "" || cfg.Hooks == nil || !cfg.Hooks.Matches(hooks.SessionStart, cfg.SessionStart, nil) {
		return ""
	}
	req := e.hookRequest(cfg, hooks.SessionStart)
	req.Kind = cfg.SessionStart
	if req.Kind == StartResume || req.Kind == StartFork {
		entries := st.tr.Entries()
		for i := len(entries) - 1; i >= 0; i-- {
			if entries[i].Role == model.RoleAssistant {
				req.ContextTokens = EstimateTokens(st.tr.Size())
				req.SinceResponse = max(0, int64(e.now(cfg).Sub(entries[i].Timestamp)/time.Second))
				break
			}
		}
	}
	out := e.runHooks(ctx, cfg, req)
	if out.Title != "" && req.Kind != StartClear && cfg.SetTitle != nil {
		cfg.SetTitle(out.Title)
	}
	if out.Watch != nil && cfg.WatchPaths != nil {
		cfg.WatchPaths(*out.Watch)
	}
	if out.ReloadSkills && cfg.SkillsAgain != nil {
		cfg.Skills = cfg.SkillsAgain(ctx)
		st.tools = e.buildTools(cfg, st.ws, st.tr)
	}
	if first := strings.TrimSpace(out.FirstMessage); first != "" && cfg.Reply == "" && !cfg.SetupOnly && !cfg.resumesCall && taskFlag(cfg, "await_background_agents") {
		if !cfg.NoPrompt {
			cfg.next = &nextPrompt{text: cfg.Prompt, mentions: cfg.FileMentions, named: cfg.NamedFiles, images: cfg.Images}
		}
		cfg.Prompt, cfg.NoPrompt = first, false
		cfg.FileMentions, cfg.NamedFiles, cfg.Images = nil, nil, nil
	}
	return hookBlock(hookNotes(st.ws, hooks.SessionStart, out.Context))
}

// nextPrompt is the person's prompt while a print-mode run answers the message
// a SessionStart hook began it with.
type nextPrompt struct {
	text            string
	mentions, named []string
	images          []ImageRef
}

// goOn adds the prompt that waits, if any, once the message before it is
// answered. A UserPromptSubmit hook can stop it: then the run ends there.
func (e *EngineImpl) goOn(ctx context.Context, cfg *Config, st *runState) (bool, error) {
	p := cfg.next
	if p == nil {
		return false, nil
	}
	cfg.next, cfg.Prompt = nil, p.text
	add, blocked := e.promptHook(ctx, cfg, st, p.text, p.images)
	if err := ctx.Err(); err != nil {
		return false, errs.Errorf("runtime: %w", err)
	}
	if blocked != "" {
		return false, errs.Errorf("%w: %s", errPromptBlocked, blocked)
	}
	more, blocked := e.expansionHook(ctx, cfg, st)
	if blocked != "" {
		return false, errs.Errorf("%w: %s", errExpansionBlocked, blocked)
	}
	add += more
	text, err := "", error(nil)
	if name, args, ok := invokedBundled(cfg); ok {
		if text, _, err = e.bundledPrompt(ctx, cfg, st.ws.Workspace, name, args); text == "" {
			text = p.text
		}
	} else {
		text, err = e.userPrompt(ctx, cfg, st.ws, st.tools)
	}
	if err != nil {
		return false, err
	}
	files, block, pictures := e.mentionFiles(ctx, cfg, st, p.mentions, p.named)
	st.tr.Append(TranscriptEntry{Role: model.RoleUser, Content: text + add + block + unknownCommandNote(cfg), Images: append(slices.Clip(p.images), pictures...),
		Timestamp: e.now(cfg), Shown: &core.Shown{Text: p.text, Files: files}})
	return true, nil
}

// hookBlock sets hook text apart from the prompt it is added to.
//
//go:noinline
func hookBlock(notes []string) string {
	if len(notes) == 0 {
		return ""
	}
	return "\n\n<hook-output>\n" + strings.Join(notes, "\n\n") + "\n</hook-output>"
}

// CompactHooks runs the hooks around one compaction.
type CompactHooks struct {
	Hooks HookRunner
	// Request is the event's common part.
	Request func(event string) hooks.Request
	Emit    hooks.Emit
	WS      *Workspace
	// Agent says that a subagent compacts itself: no session starts anew.
	Agent bool
}

// before runs PreCompact and returns what it adds to the instructions.
func (c *CompactHooks) before(ctx context.Context, trigger CompactTrigger, instructions string) (string, error) {
	kind := "auto"
	if trigger == CompactManual {
		kind = "manual"
	}
	if c == nil || c.Hooks == nil || !c.Hooks.Matches(hooks.PreCompact, kind, nil) {
		return "", nil
	}
	req := c.Request(hooks.PreCompact)
	req.Kind, req.Instructions = kind, strings.TrimSpace(instructions)
	out := c.Hooks.Run(ctx, req, c.Emit)
	if err := ctx.Err(); err != nil {
		return "", errs.Errorf("compact: %w", err)
	}
	if out.Decision == hooks.Block {
		return "", errs.Errorf("%w: %s", ErrCompactBlocked, truncateRunes(out.Reason, hookTextMax))
	}
	for i, t := range out.Context {
		if short := truncateRunes(t, hookTextMax); short != t {
			out.Context[i] = short + "\n[cut]"
		}
	}
	return strings.Join(out.Context, "\n\n"), nil
}

// done runs PostCompact, which decides nothing.
func (c *CompactHooks) done(ctx context.Context, trigger CompactTrigger, summary string) {
	kind := "auto"
	if trigger == CompactManual {
		kind = "manual"
	}
	if c == nil || c.Hooks == nil || !c.Hooks.Matches(hooks.PostCompact, kind, nil) {
		return
	}
	req := c.Request(hooks.PostCompact)
	req.Kind, req.Summary = kind, summary
	c.Hooks.Run(ctx, req, c.Emit)
}

// reloaded tells the InstructionsLoaded hooks which files the conversation
// goes on with. Nothing waits for them.
func (c *CompactHooks) reloaded(ctx context.Context, files []memory.Loaded) {
	if c != nil && !c.Agent && c.Hooks != nil {
		inBackground(ctx, c.Hooks, c.Emit, instructionsLoaded(c.Hooks, c.Request, "compact", files))
	}
}

// after runs SessionStart for the compacted conversation and returns the text
// to keep with its summary.
func (c *CompactHooks) after(ctx context.Context) string {
	if c == nil || c.Agent || c.Hooks == nil || !c.Hooks.Matches(hooks.SessionStart, StartCompact, nil) {
		return ""
	}
	req := c.Request(hooks.SessionStart)
	req.Kind = StartCompact
	return hookBlock(hookNotes(c.WS, hooks.SessionStart, c.Hooks.Run(ctx, req, c.Emit).Context))
}
