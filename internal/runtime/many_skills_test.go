package runtime_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/skills"
)

// Card #541: of 60 skills with long descriptions the model saw the first 15.
func TestTheModelSeesEverySkill(t *testing.T) {
	t.Parallel()
	run := newTestRun(t, textTurn("done", model.Usage{}))
	for i := range 60 {
		run.cfg.Skills = append(run.cfg.Skills, skills.Skill{Name: fmt.Sprintf("skill-%02d", i), ModelInvocable: true,
			Description: fmt.Sprintf("Does job %02d. ", i) + strings.Repeat("x", 900)})
	}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	for _, tool := range run.script.requests[0].Tools {
		if tool.Name != "skill" {
			continue
		}
		for i := range 60 {
			if !strings.Contains(tool.Description, fmt.Sprintf("- skill-%02d: Does job %02d.", i, i)) {
				t.Errorf("skill %d is not listed", i)
			}
		}
		return
	}
	t.Error("no skill tool")
}
