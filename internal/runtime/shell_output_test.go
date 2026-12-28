package runtime_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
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

// Card #473: one that ends while a turn runs is an entry of its own in it. A
// turn that stops before it reads one keeps it only when nobody can send it
// again.
func TestShellOutputDuringATurn(t *testing.T) {
	shells := runtime.NewShells()
	defer shells.Close()
	tr := newMentionRun(t)
	tr.script.turns = append(tr.script.turns, textTurn("one", model.Usage{InputTokens: 10, OutputTokens: 2}), textTurn("two", model.Usage{InputTokens: 10, OutputTokens: 2}))
	tr.cfg.Shells = shells
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	post := func(m runtime.UserMessage) {
		m.NotTyped, m.Shell = true, true
		if !shells.PostUserMessage("ses_test", m) {
			t.Error("the turn refused it")
		}
	}
	tr.script.onCall = func(n int) {
		if n == 0 {
			post(runtime.UserMessage{ID: "m1", Text: "ran a"})
			post(runtime.UserMessage{ID: "m2", Text: "ran b"})
			return
		}
		post(runtime.UserMessage{ID: "m3", Text: "its client sends it again"})
		post(runtime.UserMessage{ID: "m4", Text: "ran by one who left", Keep: true})
		stop()
	}
	_, _ = tr.engine.Run(ctx, tr.cfg)
	if len(tr.script.requests) != 2 {
		t.Fatalf("%d requests", len(tr.script.requests))
	}
	var all []string
	for _, m := range tr.script.requests[1].Messages {
		all = append(all, m.Content)
	}
	said := strings.Join(all, "\n")
	if strings.Count(said, "ran a") != 1 || strings.Count(said, "ran b") != 1 || strings.Contains(said, "while you were working") {
		t.Fatalf("the model reads %q", said)
	}
	file := runtime.NewTranscript(tr.cfg.TranscriptPath)
	if err := file.Load(); err != nil {
		t.Fatal(err)
	}
	saved := ""
	for _, e := range file.Entries() {
		saved += e.Content + "\n"
	}
	if strings.Count(saved, "ran by one who left") != 1 || strings.Contains(saved, "its client") {
		t.Fatalf("the conversation has %s", saved)
	}
}
