package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// With --disable-slash-commands a prompt is text for the model, whatever it
// would run otherwise: also a skill in an agent of its own, and /loop.
func TestNoSkillRunsWithTheCommandsOff(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\n---\nRULES OF APART\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, off := range []string{"true", ""} {
		for _, prompt := range []string{"/apart x", "/here x", "/loop 5m check it", "/proactive check it", "/code-review"} {
			run := newTestRun(t, textTurn("answer", model.Usage{}), textTurn("answer", model.Usage{}))
			apart := skills.Skill{Name: "apart", Dir: dir, UserInvocable: true, ModelInvocable: true, Fork: true, Wait: true}
			here := apart
			here.Name, here.Fork = "here", false
			run.cfg.Prompt, run.cfg.Skills = prompt, skills.WithBundled([]skills.Skill{apart, here}, nil)
			run.cfg.Task.Metadata = map[string]string{"disable_skills": off}
			delegated := ""
			run.engine.SetDelegator(delegatorFunc(func(_ context.Context, _, input string) (string, error) {
				delegated = input
				return "done", nil
			}))
			_, err := run.engine.Run(context.Background(), run.cfg)
			asText := len(run.script.requests) > 0 && strings.Contains(run.script.requests[0].Messages[0].Content, prompt) &&
				!strings.Contains(run.script.requests[0].Messages[0].Content, "<command-name>")
			if off == "" {
				if asText && prompt != "/code-review" {
					t.Errorf("%s went to the model as text with the commands on", prompt)
				}
				continue
			}
			if err != nil || !asText || delegated != "" {
				t.Errorf("%s: err %v, sent as typed %v, a subagent got %q", prompt, err, asText, delegated)
			}
		}
	}
}
