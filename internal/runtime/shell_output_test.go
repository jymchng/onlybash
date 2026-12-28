package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
)

// Commands the person ran without an answer are entries before the prompt, and
// the model reads them with it.
func TestShellOutputComesBeforeThePrompt(t *testing.T) {
	tr := newMentionRun(t)
	tr.script.turns = append(tr.script.turns, textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}))
	tr.cfg.ShellOutput = []string{"ran one", "ran two"}
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, m := range tr.script.requests[0].Messages {
		if m.Role == model.RoleUser {
			said = append(said, m.Content)
		}
	}
	all := strings.Join(said, "\n")
	one, two, prompt := strings.Index(all, "ran one"), strings.Index(all, "ran two"), strings.Index(all, tr.cfg.Prompt)
	if one < 0 || two < one || prompt < two {
		t.Fatalf("%d %d %d in %q", one, two, prompt, all)
	}
	if typed, _ := savedPrompt(t, tr); typed != tr.cfg.Prompt {
		t.Fatalf("the prompt is shown as %q", typed)
	}
}
