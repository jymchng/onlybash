package runtime_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/memory"
	"github.com/jymchng/onlybash/internal/model"
)

// Card #488, --exclude-dynamic-system-prompt-sections: two people in two
// folders send the same system prompt, byte for byte, and what is theirs is in
// the first message. A conversation keeps how it began.
func TestMovedSections(t *testing.T) {
	t.Parallel()
	const key = "exclude_dynamic_system_prompt_sections"
	type conversation struct {
		run  *testRun
		name string
	}
	begin := func(name string) conversation {
		c := conversation{newTestRun(t), name}
		if err := os.WriteFile(filepath.Join(c.run.workdir, "AGENTS.md"), []byte("RULES-OF-"+name+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return c
	}
	turn := func(c conversation, meta map[string]string) model.Request {
		t.Helper()
		run := newTestRun(t, textTurn("ok", model.Usage{InputTokens: 10, OutputTokens: 2}))
		run.cfg.Workspace, run.cfg.TranscriptPath = c.run.workdir, c.run.cfg.TranscriptPath
		run.cfg.MemoryFiles, run.cfg.Writing = []memory.File{{Root: c.run.workdir, Name: "AGENTS.md", Scope: "Project"}}, "Answer like "+c.name
		run.cfg.Task.Metadata = meta
		if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
			t.Fatal(err)
		}
		return run.script.requests[0]
	}
	on := map[string]string{key: "true"}
	a, b := begin("ANN"), begin("BOB")
	ra, rb := turn(a, on), turn(b, on)
	if ra.System != rb.System {
		t.Errorf("two system prompts:\n%s\n---\n%s", ra.System, rb.System)
	}
	if !strings.Contains(ra.System, "## Doing tasks") || !strings.Contains(ra.System, "## Finishing") {
		t.Errorf("too much was taken out:\n%s", ra.System)
	}
	firstOf := func(r model.Request) string { return r.Messages[0].Content }
	for _, want := range []string{"Workspace root: " + a.run.workdir, "Today's date: ", "RULES-OF-ANN", "Answer like ANN"} {
		if !strings.Contains(firstOf(ra), want) || strings.Contains(ra.System, want) {
			t.Errorf("%q: in the first message %t, in the system prompt %t", want, strings.Contains(firstOf(ra), want), strings.Contains(ra.System, want))
		}
	}
	if !strings.HasSuffix(firstOf(ra), "do the thing") {
		t.Errorf("the prompt does not end the first message: %s", firstOf(ra))
	}
	// Resumed, with or without the flag, and copied, it goes on the same.
	again := turn(a, nil)
	if again.System != ra.System || firstOf(again) != firstOf(ra) || strings.Contains(again.Messages[len(again.Messages)-1].Content, "Workspace root") {
		t.Errorf("the next turn differs:\n%s\n%s", again.System, firstOf(again))
	}
	// One that began without it stays too, and so does a prompt of one's own.
	c := begin("CID")
	without := turn(c, nil)
	if !strings.Contains(without.System, "RULES-OF-CID") || strings.Contains(firstOf(without), "Workspace root") {
		t.Errorf("without the flag: %s", firstOf(without))
	}
	if r := turn(c, on); r.System != without.System {
		t.Error("the flag changed a conversation that had begun")
	}
	own := turn(begin("DAN"), map[string]string{key: "true", "system_prompt": "Be brief."})
	if !strings.Contains(own.System, "RULES-OF-DAN") || firstOf(own) != "do the thing" {
		t.Errorf("with --system-prompt:\n%s\n%s", own.System, firstOf(own))
	}
}
