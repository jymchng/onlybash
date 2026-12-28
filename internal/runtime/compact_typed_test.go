package runtime_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
)

// Card #469: /compact as the prompt of -p summarises the conversation. The
// model was told before that there is no such command.
func TestCompactAsAPrompt(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: d\n---\nDo it.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	long := []runtime.TranscriptEntry{
		{Role: model.RoleUser, Content: strings.Repeat("long question ", 2000)},
		{Role: model.RoleAssistant, Content: "answer"},
	}
	for name, c := range map[string]struct {
		prompt  string
		before  []runtime.TranscriptEntry
		skills  []skills.Skill
		flag    string // disable_skills
		reply   error
		output  string // begins with
		entries int    // in the transcript afterwards
		calls   int
	}{
		"summarises":          {"/compact keep the names", long, nil, "", nil, "Compacted the conversation", 1, 1},
		"nothing yet":         {"/compact", nil, nil, "", nil, "Not enough messages to compact.", 0, 0},
		"not smaller":         {"/compact", []runtime.TranscriptEntry{{Role: model.RoleUser, Content: "hi"}, {Role: model.RoleAssistant, Content: "ho"}}, nil, "", nil, "Not compacted: the summary is not smaller", 2, 1},
		"the model fails":     {"/compact", long, nil, "", errors.New("the wire broke"), "", 2, 1},
		"a skill of the name": {"/compact", long, []skills.Skill{{Name: "compact", UserInvocable: true, Dir: dir}}, "", nil, "<summary>", 4, 1},
		"commands are off":    {"/compact", long, nil, "true", nil, "<summary>", 4, 1},
	} {
		run := newTestRun(t)
		run.cfg.Prompt, run.cfg.Skills = c.prompt, c.skills
		run.cfg.Task.Metadata = map[string]string{"disable_skills": c.flag}
		tr := runtime.NewTranscript(run.cfg.TranscriptPath)
		if err := tr.Replace(c.before); err != nil {
			t.Fatal(err)
		}
		var asked []model.Request
		run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
			if asked = append(asked, req); c.reply != nil {
				return nil, c.reply
			}
			return textTurn(summaryReply, model.Usage{InputTokens: 7000, OutputTokens: 50}), nil
		})
		res, err := run.engine.Run(context.Background(), run.cfg)
		if c.reply != nil {
			if err == nil || !strings.Contains(err.Error(), "the wire broke") || run.eventOfType("task.failed") == nil {
				t.Errorf("%s: %v", name, err)
			}
		} else if err != nil || !strings.Contains(res.Output, c.output) || run.eventOfType("task.completed") == nil {
			t.Errorf("%s: %+v %v", name, res, err)
		}
		if err := tr.Load(); err != nil {
			t.Fatal(err)
		}
		if tr.Len() != c.entries || len(asked) != c.calls {
			t.Errorf("%s: %d entries, want %d; %d requests, want %d", name, tr.Len(), c.entries, len(asked), c.calls)
		}
		if name != "summarises" {
			continue
		}
		if ev := run.eventOfType("context.compacted"); ev == nil || ev.Data["trigger"] != "manual" {
			t.Errorf("context.compacted = %+v", ev)
		}
		if ask := asked[0].Messages[0].Content; !strings.Contains(ask, "keep the names") || strings.Contains(ask, "/compact") {
			t.Errorf("the request: %s", ask)
		}
		if s := tr.Entries()[0].Content; !runtime.IsSummary(s) || strings.Contains(s, "Continue the conversation") {
			t.Errorf("the summary: %s", s)
		}
		if res.Usage.Total() == 0 {
			t.Error("its tokens are not counted")
		}
	}
}
