package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// partialAnswer is what a subagent says that reached its maxTurns: its last
// words in this run, marked as partial.
func partialAnswer(entries []TranscriptEntry, taskID string, turns int) string {
	said := "It had said nothing yet."
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Role == model.RoleUser && e.TaskID == taskID && taskID != "" {
			break // earlier runs of the same agent
		}
		if e.Role == model.RoleAssistant && strings.TrimSpace(e.Content) != "" {
			said = "Its last words:\n\n" + strings.TrimSpace(e.Content)
			break
		}
	}
	return fmt.Sprintf("[Partial: the agent stopped at its limit of %d turns (maxTurns), before it was done. A message lets it go on.] %s", turns, said)
}

// preloaded is the text of the skills a subagent starts with, "" for none. One
// that cannot be loaded is named: the agent then knows what it lacks.
func (e *EngineImpl) preloaded(ctx context.Context, cfg *Config, ws *Workspace, tools *toolRegistry) string {
	var b strings.Builder
	for _, name := range cfg.PreloadSkills {
		sk, ok := skills.Find(cfg.Skills, name)
		if !ok || !sk.ModelInvocable || !sk.Enabled() {
			continue
		}
		text, err := e.skillText(ctx, cfg, ws, tools, sk, "", byOther)
		if err != nil {
			fmt.Fprintf(&b, "The skill %q is not loaded: %v\n\n", sk.Name, err)
			continue
		}
		cfg.useSkill(sk)
		text, _ = truncateOutput(text, e.toolOutputBudget(cfg), "instructions")
		b.WriteString(cfg.loads(sk.Name, sk.Dir, fmt.Sprintf("The skill %q (directory: %s) is loaded. Its instructions:\n\n%s", sk.Name, sk.Dir, strings.TrimSpace(text))) + "\n\n")
	}
	if b.Len() == 0 {
		return ""
	}
	return b.String() + "The task:\n\n"
}
