package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

// Card #426: a use by the person or by the model is counted, only as a number,
// and -p gets the report without a model.
func TestSkillUsesAndDoctor(t *testing.T) {
	var reqs []model.Request
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		reqs = append(reqs, req)
		if last := req.Messages[len(req.Messages)-1]; last.Role == model.RoleUser && strings.Contains(last.Content, "use beta now") {
			return answer("", model.ToolCall{ID: "c1", Name: "skill", Arguments: `{"name":"beta"}`}), nil
		}
		return answer("ok"), nil
	})
	project := t.TempDir()
	for name, front := range map[string]string{"alpha": "", "beta": "", "gamma": ""} {
		dir := filepath.Join(config.Home(), "skills", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\ndescription: about "+name+"\n"+front+"---\nBODY "+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(prompt string, meta ...string) *core.Task {
		t.Helper()
		md := map[string]string{ProjectDirKey: project, NoApprovalQueueKey: "true"}
		for _, k := range meta {
			md[k] = "true"
		}
		task := waitTask(t, w.srv, w.mustSubmit("", prompt, md))
		if task.State != core.TaskCompleted {
			t.Fatalf("%s: %s %s", prompt, task.State, task.Error)
		}
		return task
	}
	if s := run("/skill-doctor").Result; len(reqs) != 0 || !strings.Contains(s, "No skill has run") {
		t.Errorf("%d requests, %q", len(reqs), s)
	}
	run("/alpha /beta a secret word", InteractiveKey)
	run("/alpha /beta x") // only the first: nobody is at a prompt
	run("use beta now")
	if u := config.SkillUses(); u.Count["alpha"] != 2 || u.Count["beta"] != 2 || len(u.Count) != 2 || u.Since.IsZero() {
		t.Errorf("%+v", u)
	}
	raw, err := os.ReadFile(filepath.Join(config.Home(), "skill-uses.json"))
	var fields map[string]any
	if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 2 || strings.Contains(string(raw), "secret") {
		t.Errorf("%v %s", err, raw)
	}
	n := len(reqs)
	s := run("/skill-doctor").Result
	if g, a := strings.Index(s, "gamma"), strings.Index(s, "alpha"); len(reqs) != n || g < 0 || a < g || !strings.Contains(s, "used 2 times") || strings.Contains(s, "code-review") {
		t.Errorf("%d requests\n%s", len(reqs)-n, s)
	}
	if l := w.srv.ext.Skills(context.Background(), project, "", api.Folders{}); l.Uses == nil || l.Uses.Count["alpha"] != 2 {
		t.Errorf("GET /v1/skills: %+v", l.Uses)
	}

	// Two runs at once lose no count, and a broken file starts again.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := config.CountSkill("gamma"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if u := config.SkillUses(); u.Count["gamma"] != 8 {
		t.Errorf("%+v", u)
	}
	if err := os.WriteFile(filepath.Join(config.Home(), "skill-uses.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := config.CountSkill("gamma"); err != nil || config.SkillUses().Count["gamma"] != 1 {
		t.Errorf("%v %+v", err, config.SkillUses())
	}
}
