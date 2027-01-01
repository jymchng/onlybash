package runtime

// What auto mode blocks, and how the person allows it (PRD-076), after
// Claude Code: a blocked command is listed in /permissions, where it can be
// approved for one retry, and the third block in a row or the 20th in total
// is a question. Only the auto branch of judge comes here, after the rules:
// what a deny rule refuses is never offered.

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/core"
)

// Claude Code's thresholds; it has no setting for them either.
const (
	autoBlocksInARow  = 3
	autoBlocksInTotal = 20
	autoAnswerTime    = 2 * time.Minute

	maxAutoBlocks   = 20      // listed per session
	maxBlockDetail  = 8 << 10 // a longer command cannot be approved
	maxRefusedInRow = 20      // with NoPrompts, ends the turn

	// goAheadWithin is how many of the person's next messages can be the one
	// that says "go ahead" after a fixed check refused something.
	goAheadWithin = 3
)

// ActionAutoBlock is the Action of the question about a blocked command.
const ActionAutoBlock = "auto_mode_block"

const (
	autoYes    = "Yes, this once"
	autoAlways = "Yes, and always allow exactly this command in this session"
)

// autoBlock is a listed block and the exact text it approves.
type autoBlock struct {
	core.AutoBlock
	exact  string
	rule   string // of a closed path: what a saved yes is
	ranIn  string // the folder
	handed bool   // HandUp gave it to the main conversation
	fresh  bool   // of a subagent: no client was told of it yet
}

// autoAction is what an approval is for. dir is the folder for what a subagent
// was refused, "" for the conversation's own.
type autoAction struct{ tool, detail, dir string }

// autoState is one session's blocks.
type autoState struct {
	run, total int
	waited     bool // this run's question with a time limit was asked
	refused    int  // calls refused in a row, for NoPrompts
	blocks     []autoBlock
	approved   map[autoAction]bool // true: for the session, false: once
	// heard counts what the person wrote; refusedAt is one more than it
	// was at the last refusal by a fixed check, 0 when none is open.
	heard, refusedAt int
}

// autoLocked is the session's state. Hold r.mu.
func (r *Modes) autoLocked(sessionID string) *autoState {
	s := r.auto[sessionID]
	if s == nil {
		if r.auto == nil {
			r.auto = map[string]*autoState{}
		}
		s = &autoState{approved: map[autoAction]bool{}}
		r.auto[sessionID] = s
	}
	return s
}

func (s *autoState) forget(a autoAction) {
	s.blocks = slices.DeleteFunc(s.blocks, func(b autoBlock) bool { return b.action() == a })
}

func (b *autoBlock) action() autoAction { return autoAction{b.Tool, b.exact, b.Dir} }

// goAhead reports whether the person wrote something since a fixed check
// refused a command. No judge reads those words, so they allow nothing: the
// next command such a check refuses is a question, and its answer decides.
func (s *autoState) goAhead() bool {
	n := s.heard + 1 - s.refusedAt
	return s.refusedAt > 0 && n > 0 && n <= goAheadWithin
}

func (s *autoState) resume() { s.run, s.waited = 0, false }

// AutoBlocks lists a session's blocked actions, newest first.
func (r *Modes) AutoBlocks(sessionID string) []core.AutoBlock {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []core.AutoBlock
	if s := r.auto[sessionID]; s != nil {
		for _, b := range s.blocks {
			out = append(out, b.AutoBlock)
		}
	}
	return out
}

// ApproveAutoBlock lets a blocked action run once, or with always for the
// rest of the session, and takes it off the list. found is false for an
// unknown block, ok for one that cannot be approved.
func (r *Modes) ApproveAutoBlock(sessionID, id string, always bool) (found, ok bool) {
	if r == nil {
		return false, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.auto[sessionID]
	if s == nil {
		return false, false
	}
	i := slices.IndexFunc(s.blocks, func(b autoBlock) bool { return b.ID == id })
	if i < 0 {
		return false, false
	}
	b := s.blocks[i]
	if !b.Approvable {
		return true, false
	}
	a := b.action()
	s.approved[a] = always || s.approved[a]
	s.forget(a)
	return true, true
}

// useApproval reports whether the person approved exactly this action, and
// spends a one-time approval. What was approved after a subagent was refused
// holds for the whole conversation, in the folder dir.
func (r *Modes) useApproval(sessionID, conversation string, a autoAction, dir string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.autoLocked(sessionID)
	from := s
	always, ok := s.approved[a]
	if up := r.auto[conversation]; !ok && up != nil {
		a.dir, from = dir, up
		always, ok = up.approved[a]
	}
	if !ok {
		return false
	}
	if !always {
		delete(from.approved, a)
	}
	s.resume()
	return true
}

// approvedBlock is useApproval for a call of this run.
func (cfg *Config) approvedBlock(tool, detail string) bool {
	conversation := cfg.Session.ID
	if cfg.Judge != nil && cfg.Judge.Conversation != "" {
		conversation = cfg.Judge.Conversation
	}
	return cfg.Modes.useApproval(cfg.Session.ID, conversation, autoAction{tool: tool, detail: detail}, cfg.Workspace)
}

// HandUp lists what a subagent that ended was refused in its conversation too,
// where the person can approve it, in the folder where it was refused, or in
// the conversation's when that was a worktree which is gone. With tell it returns how many of the
// conversation's no client was told of. A dangerous removal and what a deny
// rule refuses are in no such list.
func (r *Modes) HandUp(sessionID, conversation, agent, folder string, tell bool) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.auto[sessionID]; s != nil && sessionID != conversation {
		for i := len(s.blocks) - 1; i >= 0; i-- { // the newest is listed last, on top
			b := s.blocks[i]
			if b.handed || !b.Approvable || b.Tool == ToolNetwork || b.Tool == ToolPath {
				continue
			}
			s.blocks[i].handed = true
			b.Agent, b.Dir, b.fresh = agent, b.ranIn, true
			if _, err := os.Stat(b.Dir); err != nil && folder != "" {
				b.Dir = folder
			}
			b.Reason = "Subagent " + agent + " · " + b.Reason
			r.autoLocked(conversation).list(b)
		}
	}
	n := 0
	if s := r.auto[conversation]; tell && s != nil {
		for i := range s.blocks {
			if s.blocks[i].fresh {
				s.blocks[i].fresh = false
				n++
			}
		}
	}
	return n
}

// ToolNetwork is the tool of a block about a host that sandboxed commands may
// not connect to; Detail is the host. Approved, it holds for the session.
const ToolNetwork = "network"

// RefuseHost reports whether a sandboxed command may not connect to host, and
// lists it for the person to allow.
func (r *Modes) RefuseHost(sessionID, host string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.autoLocked(sessionID)
	a := autoAction{tool: ToolNetwork, detail: host}
	if _, ok := s.approved[a]; ok {
		return false
	}
	s.list(autoBlock{exact: host, AutoBlock: core.AutoBlock{ID: core.NewID("blk_"), Tool: ToolNetwork, Detail: visibleCommand(host),
		At: core.Now(), Approvable: len(host) < 256, Reason: "Sandbox: a command wanted to connect to this host, which you have not allowed."}})
	return true
}

// ClosedHostReason is why a host cannot be allowed where by, a setting with
// its file, closes all but the listed ones.
func ClosedHostReason(by string) string {
	return "Sandbox: commands can connect to listed hosts only, and no other can be allowed here (" + by + ")."
}

// ListClosedHost lists a host that was refused and that nobody can allow.
func (r *Modes) ListClosedHost(sessionID, host, by string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.autoLocked(sessionID).list(autoBlock{exact: host, AutoBlock: core.AutoBlock{ID: core.NewID("blk_"), Tool: ToolNetwork, Detail: visibleCommand(host),
		At: core.Now(), Reason: ClosedHostReason(by)}})
}

// BlockedHost is the host of a listed block, "" for one about another thing.
func (r *Modes) BlockedHost(sessionID, id string) string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.auto[sessionID]; s != nil {
		for _, b := range s.blocks {
			if b.ID == id && b.Tool == ToolNetwork {
				return b.exact
			}
		}
	}
	return ""
}

// countBlock counts a block and says whether it is due a question, and
// whether that question has a time limit: the first of a run does. fixed is
// set for a block by a fixed check.
func (r *Modes) countBlock(sessionID string, fixed bool) (due, limited bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.autoLocked(sessionID)
	s.run++
	s.total++
	inARow := s.run >= autoBlocksInARow
	if fixed {
		inARow = inARow || s.goAhead()
		s.refusedAt = s.heard + 1
	}
	return inARow || s.total >= autoBlocksInTotal, inARow && !s.waited
}

// askingBlock notes that the person is being asked.
func (r *Modes) askingBlock(sessionID string, limited bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.autoLocked(sessionID)
	if s.total >= autoBlocksInTotal {
		s.total = 0
	}
	s.waited = s.waited || limited
	s.refusedAt = 0 // asked: another "go ahead" is for another refusal
}

// allowBlocked ends the run of blocks: an action was allowed.
func (r *Modes) allowBlocked(sessionID string, a autoAction, always bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.autoLocked(sessionID)
	if always {
		s.approved[a] = true
	}
	s.forget(a)
	s.resume()
}

func (r *Modes) listBlock(sessionID string, b autoBlock) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.autoLocked(sessionID).list(b)
}

func (s *autoState) list(b autoBlock) {
	s.forget(b.action())
	s.blocks = slices.Insert(s.blocks, 0, b)
	if len(s.blocks) > maxAutoBlocks {
		s.blocks = s.blocks[:maxAutoBlocks]
	}
}

// autoRan ends a run of blocks when auto mode let an action run on its own
// judgement. As in Claude Code, reading and editing files do not end it.
func (r *Modes) autoRan(cfg *Config, class permClass, detail string) {
	if r == nil || cfg.Session == nil || class == permEdit || (class == permExec && readOnlyCommand(detail, cfg.Workspace)) {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.auto[cfg.Session.ID]; s != nil {
		s.resume()
	}
}

// HoldQuestion lifts the time limit of a question: the person is there.
func (r *Modes) HoldQuestion(approvalID string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.held == nil {
		r.held = map[string]bool{}
	}
	r.held[approvalID] = true
}

// QuestionHeld reports whether HoldQuestion was called; done forgets it.
func (r *Modes) QuestionHeld(approvalID string, done bool) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	held := r.held[approvalID]
	if done {
		delete(r.held, approvalID)
	}
	return held
}

// approvableBlock reports whether a person can approve a blocked action by
// what is shown of it: an edit is known by its path only, which does not say
// what changes.
func approvableBlock(class permClass, detail string) bool {
	return class != permEdit && len(detail) <= maxBlockDetail
}

// autoBlocked refuses an action auto mode found risky, unless the person
// approved exactly it, or answers so now. why is what the judge says, "" for
// the fixed checks.
func (e *EngineImpl) autoBlocked(ctx context.Context, cfg *Config, class permClass, tool, detail, why string) *toolResult {
	because, reason := "because it could be destructive or reach outside the project", "It could be destructive or reach outside the project."
	if why != "" {
		because, reason = "after a model checked it ("+why+")", why
	}
	writes, files := "", []map[string]string(nil)
	if class == permExec {
		if w := writesElsewhere(cfg, detail, cfg.Workspace); w != nil {
			writes = " It would write to " + w.list() + "."
			files = w.parts()
		}
	}
	retry := ""
	if why == "" && approvableBlock(class, detail) && permissionPrompt(cfg) != nil && !taskFlag(cfg, UnattendedKey) {
		retry = " When they answer that you should go ahead, run the same command again: they are asked about it then."
	}
	refusal := errorResult("Auto mode blocked this action %s: %s.%s Do not try to get the same effect another way. If it is needed, tell the user what you want to run and why; they can allow it in /permissions (Recently blocked), run it themselves or switch modes (shift+tab).%s", because, detail, writes, retry)
	refusal.why("auto_mode", "reason", why)
	if files != nil {
		refusal.refusal["writes"] = files
	}
	if cfg.Session == nil || cfg.Modes == nil {
		e.deniedHook(ctx, cfg, &refusal)
		return &refusal
	}
	session, action := cfg.Session.ID, autoAction{tool: tool, detail: detail}
	approvable := approvableBlock(class, detail)
	if approvable && cfg.approvedBlock(tool, detail) {
		return nil
	}
	due, limited := cfg.Modes.countBlock(session, why == "")
	if due && approvable {
		if r, answered := e.askBlocked(ctx, cfg, class, action, reason+writes, limited); answered {
			return r
		}
	}
	shown := detail
	if len(shown) > maxBlockDetail {
		shown = strings.ToValidUTF8(shown[:maxBlockDetail], "") + "…"
	}
	cfg.Modes.listBlock(session, autoBlock{exact: detail, ranIn: cfg.Workspace, AutoBlock: core.AutoBlock{
		ID: core.NewID("blk_"), Tool: tool, Detail: visibleCommand(shown), At: e.now(cfg), Approvable: approvable,
		Reason: "Auto mode: " + strings.ToLower(reason[:1]) + reason[1:] + writes, Refusal: refusal.refusal,
	}})
	e.deniedHook(ctx, cfg, &refusal)
	return &refusal
}

// askBlocked asks about a blocked command: the PermissionRequest hooks, then
// the permission prompt tool or the person. answered is false when there is
// none of them or the time ran out.
func (e *EngineImpl) askBlocked(ctx context.Context, cfg *Config, class permClass, a autoAction, reason string, limited bool) (_ *toolResult, answered bool) {
	session := cfg.Session.ID
	allow := func(always bool) (*toolResult, bool) {
		cfg.Modes.allowBlocked(session, a, always)
		return nil, true
	}
	if r, done := e.permissionHook(ctx, cfg, false, ""); done {
		if r == nil {
			return allow(false)
		}
		return r, true
	}
	if name := promptToolName(cfg); name != "" {
		cfg.Modes.askingBlock(session, false)
		if r := e.askPromptTool(ctx, cfg, name, class, a.tool, a.detail); r != nil {
			return r, true
		}
		return allow(false)
	}
	ask := permissionPrompt(cfg)
	if ask == nil || taskFlag(cfg, UnattendedKey) {
		return nil, false
	}
	q := core.Question{
		Kind:     core.QuestionPermission,
		Action:   ActionAutoBlock,
		Header:   "Blocked by auto mode",
		Question: blockedText(class, a) + "\n\n" + reason + " Do you want to allow it?",
		Options: []core.QuestionOption{
			{Label: autoYes, Scope: core.ScopeOnce},
			{Label: autoAlways},
			{Label: "No, and tell OnlyBash what to do differently (esc)", Scope: core.ScopeNo},
		},
	}
	if limited {
		q.TimeoutSeconds = int(autoAnswerTime / time.Second)
	}
	cfg.Modes.askingBlock(session, limited)
	answer, comment, err := askPermission(ctx, ask, q)
	switch {
	case errors.Is(err, ErrNoAnswer):
		return nil, false
	case errors.Is(err, ErrDeclined):
		return stopResult(), true
	case err != nil:
		r := errorResult("permission prompt failed: %v", err)
		return &r, true
	case answer == autoYes:
		return allow(false)
	case answer == autoAlways:
		return allow(true)
	}
	return declineResult(answer, comment), true
}

// blockedText is the action as the question shows it.
func blockedText(class permClass, a autoAction) string {
	if class == permExec {
		return visibleCommand(a.detail)
	}
	return visibleCommand(a.tool + " " + a.detail)
}

// endRefusedTurn ends the turn at the 20th refusal in a row when the
// settings say to refuse instead of asking: nobody will change the answer.
func (e *EngineImpl) endRefusedTurn(cfg *Config, r *toolResult) {
	if !cfg.NoPrompts || cfg.Session == nil || cfg.Modes == nil {
		return
	}
	cfg.Modes.mu.Lock()
	defer cfg.Modes.mu.Unlock()
	s := cfg.Modes.autoLocked(cfg.Session.ID)
	if r == nil {
		s.refused = 0
		return
	}
	if s.refused++; s.refused >= maxRefusedInRow {
		s.refused = 0
		r.stop = true
	}
}
