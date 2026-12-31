package server

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/api"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/runtime"
)

// FileChanged and ConfigChange hooks hear of changes between the turns too,
// until the session ends.
func TestFileWatchHooks(t *testing.T) {
	defer func(d time.Duration, n int) { watchEvery, watchSkills = d, n }(watchEvery, watchSkills)
	watchEvery, watchSkills = 20*time.Millisecond, 2
	h := newHookHarness(t, texts(3))
	more := filepath.Join(t.TempDir(), "more.txt")
	log := `cat >> ` + h.mark + `; echo >> ` + h.mark
	h.write(h.shared(), `{"hooks":{
		"SessionStart":[{"hooks":[{"type":"command","command":"echo '{\"hookSpecificOutput\":{\"hookEventName\":\"SessionStart\",\"watchPaths\":[\"`+more+`\"]}}'"}]}],
		"FileChanged":[{"matcher":".env","hooks":[{"type":"command","command":"`+log+`"}]},{"hooks":[{"type":"command","command":"`+log+`"}]}],
		"ConfigChange":[{"hooks":[{"type":"command","command":"`+log+`; exit 2"}]}]}}`)
	h.approve()
	env := filepath.Join(h.project, ".env")
	h.write(env, "A=1")
	id := h.turn("", "one", map[string]string{SessionStartKey: "startup"}).SessionID
	time.Sleep(100 * time.Millisecond)
	if data, _ := os.ReadFile(h.mark); len(data) != 0 {
		t.Fatalf("nothing changed: %s", data)
	}
	saw := func(what string, parts ...string) {
		t.Helper()
		eventually(t, what, func() bool {
			data, _ := os.ReadFile(h.mark)
			for _, line := range strings.Split(string(data), "\n") {
				all := line != ""
				for _, p := range parts {
					all = all && strings.Contains(line, p)
				}
				if all {
					return true
				}
			}
			return false
		})
	}
	h.write(env, "A=22")
	saw("a change", `"FileChanged"`, `"event":"change"`, env)
	if err := os.Remove(env); err != nil {
		t.Fatal(err)
	}
	saw("a removal", `"event":"unlink"`, env)
	h.write(more, "x")
	saw("a file named by watchPaths", `"event":"add"`, more)
	h.write(config.SettingsPath(), `{"theme":"dark"}`)
	saw("the settings", `"ConfigChange"`, `"source":"user_settings"`)
	h.write(filepath.Join(h.project, ".onlybash", "skills", "new", "SKILL.md"), "---\nname: new\n---\nx")
	saw("a skill", `"source":"skills"`, "SKILL.md")

	over := func(what string) {
		t.Helper()
		h.srv.executor.watching.Wait()
		before, _ := os.ReadFile(h.mark)
		h.write(env, "A="+what)
		time.Sleep(100 * time.Millisecond)
		if after, _ := os.ReadFile(h.mark); len(after) != len(before) {
			t.Errorf("after %s: %s", what, after[len(before):])
		}
	}
	// A terminal that died said nothing; another opens the conversation without hooks.
	x := &extensions{exec: h.srv.executor}
	if err := x.Opened(context.Background(), id, map[string]string{"disallowed_tools": "Edit"}); err != nil {
		t.Fatal(err)
	}
	h.write(env, "A=4444")
	saw("a change, with a flag that is not about hooks", `"event":"add"`, env)
	if err := x.Opened(context.Background(), id, map[string]string{"bare": "true"}); err != nil {
		t.Fatal(err)
	}
	over("a stricter start")

	id = h.turn("", "two", nil).SessionID
	if _, err := h.srv.executor.SessionHook(context.Background(), id, api.SessionHookRequest{Event: hooks.SessionEnd, Kind: "other"}); err != nil {
		t.Fatal(err)
	}
	over("the end")
}

// A WorktreeCreate hook makes the worktree of a subagent and of a background
// session. When it fails, nothing works in the shared folder instead. One
// that nobody approved does nothing.
func TestWorktreeCreateHook(t *testing.T) {
	for _, c := range []struct {
		name, cmd string
		approve   bool
	}{{"made", "", true}, {"fails", "echo no space >&2; exit 1", true}, {"not approved", "", false}} {
		t.Run(c.name, func(t *testing.T) {
			h := newHookHarness(t, texts(4))
			for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@example.test", "commit", "-q", "--allow-empty", "-m", "x"}} {
				if out, err := exec.Command("git", append([]string{"-C", h.project}, args...)...).CombinedOutput(); err != nil {
					t.Fatal(string(out))
				}
			}
			place := filepath.Join(filepath.Dir(h.mark), "wt")
			cmd := c.cmd
			if cmd == "" {
				cmd = "cat >> " + h.mark + "; mkdir -p " + place + "; echo " + place
			}
			h.write(h.shared(), `{"hooks":{"WorktreeCreate":[{"hooks":[{"type":"command","command":"`+cmd+`"}]}]}}`)
			if c.approve {
				h.approve()
			}
			res, err := h.sp.Spawn(context.Background(), runtime.SpawnRequest{Prompt: "go", ToolCallID: "c9", Isolation: "worktree"})
			if c.name == "fails" {
				if err == nil || !strings.Contains(err.Error(), "no space") {
					t.Fatal(err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			task := waitTask(t, h.srv, res.TaskID)
			_, ran := os.Stat(h.mark)
			if got := task.Metadata[ProjectDirKey]; (got == place) != c.approve || (ran == nil) != c.approve {
				t.Errorf("it works in %s; the hook ran: %v", got, ran == nil)
			}
			if task.Metadata[SettingsDirKey] == "" {
				t.Error("it lost the project's settings")
			}
			next := &core.Task{SessionID: res.SessionID, Metadata: map[string]string{ProjectDirKey: task.Metadata[ProjectDirKey]}}
			h.srv.executor.inheritSettingsDir(context.Background(), next)
			if next.Metadata[SettingsDirKey] != task.Metadata[SettingsDirKey] {
				t.Errorf("the next turn's settings are of %q", next.Metadata[SettingsDirKey])
			}
		})
	}
}
