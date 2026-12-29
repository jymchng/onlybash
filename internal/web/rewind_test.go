package web

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
)

func (l *lab) turnIn(session, text string, mode core.PermissionMode, extra map[string]string) *core.Task {
	l.t.Helper()
	if session == "" {
		return l.turn(text, mode, extra)
	}
	meta := map[string]string{"project_dir": l.dir, "interactive": "true", "no_approval_queue": "true"}
	maps.Copy(meta, extra)
	exec := core.DefaultExecutionConfig()
	exec.PermissionMode = mode
	ref, err := l.api.SubmitTask(context.Background(), "agt_w", client.TaskSubmit{Input: text, SessionID: session, Execution: &exec, Metadata: meta}, "")
	if err != nil {
		l.t.Fatal(err)
	}
	return &core.Task{ID: ref.TaskID}
}

// Going back from the browser: a dry run first, a second yes, and never over
// what something else changed.
func TestRewind(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	l := newLab(t, func(_ context.Context, req model.Request) model.Message {
		last := req.Messages[len(req.Messages)-1]
		if last.Role == model.RoleTool {
			return say("done")
		}
		for _, n := range []string{"two", "one"} {
			if strings.Contains(last.Content, n) {
				return bash("echo " + n + " > a.txt; echo " + n + " > " + n + ".txt")
			}
		}
		return say("fine")
	})
	if out, err := exec.Command("git", "-C", l.dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	b := l.browser()
	turn := func(session, text string) *core.Task {
		t.Helper()
		k := l.over(l.turnIn(session, text, core.PermAcceptEdits, map[string]string{"allowed_tools": "Bash"}).ID)
		if k.State != core.TaskCompleted {
			t.Fatalf("%s: %s %s", text, k.State, k.Error)
		}
		return k
	}
	one := turn("", "write one")
	two := turn(one.SessionID, "write two")
	at := "/web/sessions/" + one.SessionID + "/rewind"
	post := func(body map[string]any) (out rewound, st int, text string) {
		t.Helper()
		st, text = b.do("POST", at, body, nil)
		_ = json.Unmarshal([]byte(text), &out)
		return out, st, text
	}
	content := func(name string) string {
		raw, _ := os.ReadFile(filepath.Join(l.dir, name))
		return strings.TrimSpace(string(raw))
	}

	var list struct{ Prompts []earlier }
	b.get(at, &list)
	if len(list.Prompts) != 2 || list.Prompts[1].TaskID != two.ID || list.Prompts[1].Text != "write two" || !list.Prompts[1].CanFiles || list.Prompts[1].Files != 2 {
		t.Fatalf("%+v", list)
	}

	// Nothing without a second yes, nor without a look at the files first.
	for what, body := range map[string]map[string]any{
		"confirm_required": {"task_id": two.ID, "scope": "both"},
		"look_first":       {"task_id": two.ID, "scope": "both", "confirmed": true},
		"not_found":        {"task_id": "tsk_other", "scope": "conversation", "confirmed": true},
	} {
		if _, st, text := post(body); st < 400 || !strings.Contains(text, what) {
			t.Errorf("%s: %d %s", what, st, text)
		}
	}
	for _, body := range []map[string]any{{}, {"task_id": two.ID}, {"task_id": two.ID, "scope": "summary"}, {"undo": true, "scope": "summary"}, {"undo": true, "task_id": two.ID}, {"task_id": two.ID, "scope": "files", "on_conflict": "force"}} {
		if _, st, text := post(body); st != 400 {
			t.Errorf("%v: %d %s", body, st, text)
		}
	}

	// The dry run says it and writes nothing; what a person changed stays.
	l.write(filepath.Join(l.dir, "two.txt"), "mine\n")
	dry, st, text := post(map[string]any{"task_id": two.ID, "scope": "both", "dry_run": true})
	if st != 200 || dry.Conversation != "cut" || !slices.Equal(dry.Restored, []string{"a.txt"}) || len(dry.Kept) != 1 || dry.Kept[0].Path != "two.txt" || dry.Tree == "" {
		t.Fatalf("%d %s", st, text)
	}
	if content("a.txt") != "two" {
		t.Error("the dry run wrote")
	}
	// A file that changed since the look stops it.
	l.write(filepath.Join(l.dir, "a.txt"), "meanwhile\n")
	if _, st, text := post(map[string]any{"task_id": two.ID, "scope": "both", "confirmed": true, "tree": dry.Tree}); st != 409 || !strings.Contains(text, "rewind_conflict") {
		t.Errorf("%d %s", st, text)
	}
	l.write(filepath.Join(l.dir, "a.txt"), "two\n")
	did, st, text := post(map[string]any{"task_id": two.ID, "scope": "both", "confirmed": true, "tree": dry.Tree})
	if st != 200 || did.Conversation != "cut" || did.Input != "write two" || content("a.txt") != "one" || content("two.txt") != "mine" {
		t.Fatalf("%d %s: %s %s", st, text, content("a.txt"), content("two.txt"))
	}
	var in struct{ Entries []entry }
	b.get("/v1/sessions/"+one.SessionID+"/transcript", &in)
	for _, e := range in.Entries {
		if strings.Contains(e.Content, "two") {
			t.Errorf("still there: %+v", e)
		}
	}
	// And back again, the files.
	dry, st, text = post(map[string]any{"undo": true, "dry_run": true})
	if st != 200 || dry.Tree == "" {
		t.Fatalf("%d %s", st, text)
	}
	if _, st, text := post(map[string]any{"undo": true, "confirmed": true, "tree": dry.Tree}); st != 200 || content("a.txt") != "two" {
		t.Errorf("%d %s: %s", st, text, content("a.txt"))
	}
	// The first message: nothing would be left.
	if first, st, text := post(map[string]any{"task_id": one.ID, "scope": "conversation", "dry_run": true}); st != 200 || first.Conversation != "new_session" {
		t.Errorf("%d %s", st, text)
	}

	// Not in a conversation without permission checks.
	k := l.over(l.turn("hello", core.PermBypass, nil).ID)
	at = "/web/sessions/" + k.SessionID + "/rewind"
	if _, st, text := post(map[string]any{"task_id": k.ID, "scope": "conversation", "confirmed": true}); st != 403 || !strings.Contains(text, "not_from_browser") {
		t.Errorf("%d %s", st, text)
	}
}
