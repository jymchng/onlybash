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
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/hooks"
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
	return hookBlock(hookNotes(st.ws, hooks.SessionStart, out.Context))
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
