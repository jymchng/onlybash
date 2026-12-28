package runtime

import (
	"slices"
	"strings"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// The paths of sandbox.filesystem.ask: a command that meets one fails, and
// when its error names the path, the person is asked once the turn has ended,
// as for a host (see ToolNetwork).

// ToolPath is the tool of a block about such a path; Detail is the path.
// Approved, it holds for the session.
const ToolPath = "path"

// noteClosed looks for closed paths in the errors of a command that ran in
// dir, lists them for the person and tells the model which setting it is.
func (e *EngineImpl) noteClosed(cfg *Config, r *toolResult, dir string) {
	if cfg.Sandbox == nil || len(cfg.Sandbox.Closed) == 0 || r.Data == nil {
		return
	}
	closed := make([]string, len(cfg.Sandbox.Closed))
	for i, c := range cfg.Sandbox.Closed {
		closed[i] = c.Path
	}
	var text strings.Builder
	for _, k := range []string{"stdout", "stderr", "output"} {
		s, _ := r.Data[k].(string)
		text.WriteString(s + "\n")
	}
	named := sandbox.NamesClosed(closed, dir, text.String())
	if len(named) == 0 {
		return
	}
	conversation := cfg.Session.ID
	if cfg.Judge != nil && cfg.Judge.Conversation != "" {
		conversation = cfg.Judge.Conversation
	}
	var by []string
	for _, p := range named { // of two entries the person's own counts, which comes first
		c := cfg.Sandbox.Closed[slices.IndexFunc(cfg.Sandbox.Closed, func(c config.ClosedPath) bool { return c.Path == p })]
		by = append(by, c.Path+" (sandbox.filesystem.ask in "+c.File+")")
		cfg.Modes.ListClosedPath(conversation, c)
		e.emit(cfg, core.EventPathClosed, map[string]any{"path": c.Path})
	}
	r.Data["paths_closed"] = map[string]any{"paths": by, "note": closedPathsNote}
}

const closedPathsNote = "The settings close these paths to commands until the user allows them. " +
	"Do not look for another way there. Go on without them or end your turn and say what you need them for: " +
	"a user who is there is then asked. In a run without a terminal nobody is asked, and only the setting named here opens the path."

// ListClosedPath lists a closed path for the person to allow.
func (r *Modes) ListClosedPath(sessionID string, c config.ClosedPath) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	reason := "Sandbox: sandbox.filesystem.ask in " + visibleCommand(c.File) + " closes this path to commands"
	if c.Write {
		reason += " that write"
	}
	r.autoLocked(sessionID).list(autoBlock{exact: c.Path, rule: c.Rule(), AutoBlock: core.AutoBlock{ID: core.NewID("blk_"), Tool: ToolPath,
		Detail: visibleCommand(c.Path), At: core.Now(), Approvable: len(c.Path) < 4096, Reason: reason, Write: c.Write, Once: c.Session, Why: visibleCommand(c.Reason)}})
}

// PathAllowed reports whether the person allowed a closed path for this
// session.
func (r *Modes) PathAllowed(sessionID, path string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := r.auto[sessionID]
	if s == nil {
		return false
	}
	_, ok := s.approved[autoAction{tool: ToolPath, detail: path}]
	return ok
}

// ClosedPathRule is the allow rule that a saved yes to a listed path is, or
// says that a yes can only be for the session; "" for another block.
func (r *Modes) ClosedPathRule(sessionID, id string) (rule string, once bool) {
	if r == nil {
		return "", false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if s := r.auto[sessionID]; s != nil {
		for i := range s.blocks {
			if b := &s.blocks[i]; b.ID == id && b.Tool == ToolPath {
				return b.rule, b.Once
			}
		}
	}
	return "", false
}
