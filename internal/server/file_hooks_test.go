package server

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
	"github.com/jymchng/onlybash/internal/model"
)

// decide approves the hooks of a skill or agent file.
func decide(t *testing.T, project, name string) {
	t.Helper()
	for _, src := range hooks.LoadAll(project).Sources {
		if src.Kind != "" && src.Name == name {
			if err := hooks.Decide(src, hooks.Approved); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
	t.Fatalf("no hooks of %s", name)
}

func trustRepository(t *testing.T, project string) {
	t.Helper()
	if msg, err := exec.Command("git", "init", "-q", project).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, msg)
	}
	q, err := config.AskAboutFolder(project)
	if err != nil || q == nil || q.Answer(true) != nil {
		t.Fatal(q, err)
	}
}

func fileHook(event, command, more string) string {
	return "  " + event + ":\n    - hooks:\n        - type: command\n          command: \"" + command + "\"\n" + more
}

// Card #410: the hooks of a skill run from its first use to the end of the
// conversation, and only when the person approved them. once ends one after
// its first success.
func TestSkillHooks(t *testing.T) {
	useSkill := model.FakeTurn{ToolCalls: []model.ToolCall{{ID: "c1", Name: "skill", Arguments: `{"name":"guard"}`}}}
	for _, how := range []string{"typed", "by the model", "in a fork"} {
		t.Run(how, func(t *testing.T) {
			script := repeatTurns(1, "true")
			if how == "by the model" {
				script = append(script, useSkill)
			}
			h := newHookHarness(t, append(script, repeatTurns(4, "true")...))
			log := filepath.Join(t.TempDir(), "log")
			fork := ""
			if how == "in a fork" {
				fork = "context: fork\nbackground: false\n"
			}
			ran := func() string {
				data, _ := os.ReadFile(log)
				_ = os.Remove(log)
				return strings.Join(strings.Fields(string(data)), " ")
			}
			h.write(filepath.Join(os.Getenv("HOME"), ".claude", "skills", "guard", "SKILL.md"), "---\nname: guard\ndescription: d\n"+fork+"hooks:\n"+
				fileHook("PreToolUse", "echo pre >> '"+log+"'", "")+
				fileHook("PostToolUse", "echo once >> '"+log+"'; test -e '"+log+".ok'", "          once: true\n")+"---\nBe careful.\n")
			use := func(session string) *core.Task {
				if how != "by the model" {
					return h.turn(session, "/guard", nil)
				}
				return h.turn(session, "use it", nil)
			}
			id := h.turn("", "before", nil).SessionID
			if got := ran(); got != "" {
				t.Fatalf("before its use: %s", got)
			}
			task := use(id) // not approved
			if got := ran(); got != "" {
				t.Fatalf("not approved: %s", got)
			}
			held := parentEvents(t, h.srv, task.ID, "hooks.withheld")
			if len(held) != 1 || held[0].Data["file"] != "~/.claude/skills/guard/SKILL.md" || !strings.Contains(held[0].Data["how"].(string), "hooks approve --file ") {
				t.Fatalf("%+v", held)
			}
			decide(t, h.project, "guard")
			// In use since the turn before. once fails, so it stays.
			h.turn(id, "next", nil)
			if got := ran(); got != "pre once" {
				t.Fatalf("approved: %q", got)
			}
			h.write(log+".ok", "")
			h.turn(id, "next", nil)
			if got := ran(); got != "pre once" {
				t.Fatalf("the first success: %q", got)
			}
			h.turn(id, "next", nil)
			if got := ran(); got != "pre" {
				t.Fatalf("once: %q", got)
			}
			h.end(id, "clear")
			h.turn(id, "back", nil)
			if got := ran(); got != "" {
				t.Fatalf("after the end of the conversation: %q", got)
			}
		})
	}
}

// A project's file needs a trusted repository besides the approval, and an
// edit withdraws the approval.
func TestProjectSkillHooksNeedTrust(t *testing.T) {
	h := newHookHarness(t, repeatTurns(3, "true"))
	file := filepath.Join(h.project, ".claude", "skills", "guard", "SKILL.md")
	doc := "---\ndescription: d\nhooks:\n" + fileHook("PreToolUse", "touch '"+h.mark+"'", "") + "---\nBe careful.\n"
	h.write(file, doc)
	turn := func() (ran bool, reason any) {
		task := h.turn("", "/guard", nil)
		_, err := os.Stat(h.mark)
		_ = os.Remove(h.mark)
		if held := parentEvents(t, h.srv, task.ID, "hooks.withheld"); len(held) > 0 {
			reason = held[0].Data["reason"]
		}
		return err == nil, reason
	}
	decide(t, h.project, "guard")
	if ran, why := turn(); ran || why != "untrusted" {
		t.Fatal(ran, why)
	}
	trustRepository(t, h.project)
	if ran, why := turn(); !ran || why != nil {
		t.Fatal(ran, why)
	}
	h.write(file, strings.Replace(doc, "touch", "command touch", 1))
	if ran, why := turn(); ran || why != "changed" {
		t.Fatal(ran, why)
	}
}

// An agent file's hooks run in that agent only, and its Stop hook when the
// subagent ends.
func TestAgentFileHooks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test hooks are shell scripts")
	}
	h := newDefsHarness(t, bashTurn("true"), model.FakeTurn{Text: "a"}, bashTurn("true"), model.FakeTurn{Text: "b"}, bashTurn("true"), model.FakeTurn{Text: "c"})
	log := filepath.Join(t.TempDir(), "log")
	hook := "hooks:\n" + fileHook("PreToolUse", "echo pre >> '"+log+"'", "") +
		fileHook("Stop", "grep -o 'SubagentStop' | head -1 >> '"+log+"'", "")
	h.agent("guarded", hook)
	h.agent("plain", "")
	ran := func() string {
		data, _ := os.ReadFile(log)
		_ = os.Remove(log)
		return strings.Join(strings.Fields(string(data)), " ")
	}
	trustRepository(t, h.project)
	h.run(h.parent, "guarded")
	if got := ran(); got != "" {
		t.Fatalf("not approved: %q", got)
	}
	decide(t, h.project, "guarded")
	h.run(h.parent, "plain")
	if got := ran(); got != "" {
		t.Fatalf("another agent: %q", got)
	}
	h.run(h.parent, "guarded")
	if got := ran(); got != "pre SubagentStop" {
		t.Fatalf("%q", got)
	}
}

// Card #410: a daemon that restarts in the middle of a conversation, stopped or
// killed, goes on with the hooks of its skills, and a once hook that ran does
// not run again. A copy of the conversation has them too, and the end of the
// conversation takes them away for good.
func TestSkillHooksOutliveARestart(t *testing.T) {
	h := newHookHarness(t, nil)
	dir, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	start := func(dir string) {
		h.srv = crashServer(t, dir, model.NewFake(repeatTurns(4, "true")), func(o *Options) { o.LocalProjects = true })
	}
	restart := func() {
		_ = h.srv.Close()
		start(dir)
	}
	want := func(session, input, hooks string) {
		t.Helper()
		h.turn(session, input, nil)
		data, _ := os.ReadFile(log)
		_ = os.Remove(log)
		if got := strings.Join(strings.Fields(string(data)), " "); got != hooks {
			t.Fatalf("%s: %q, want %q", input, got, hooks)
		}
	}
	h.write(filepath.Join(os.Getenv("HOME"), ".claude", "skills", "guard", "SKILL.md"), "---\nname: guard\ndescription: d\nhooks:\n"+
		fileHook("PreToolUse", "echo pre >> '"+log+"'", "")+
		fileHook("PostToolUse", "echo once >> '"+log+"'", "          once: true\n")+"---\nBe careful.\n")
	decide(t, h.project, "guard")
	start(dir)
	ctx := context.Background()
	if err := h.srv.Store.CreateAgent(ctx, &core.Agent{ID: "agt_spawner", Name: "main", Model: "fake-1", Provider: "fake",
		Runtime: core.RuntimeFreehand, Execution: core.DefaultExecutionConfig(), Version: 1, CreatedAt: core.Now(), UpdatedAt: core.Now()}); err != nil {
		t.Fatal(err)
	}
	crashSeed(t, h.srv)

	h.turn(crashSession, "/guard", nil)
	state, err := os.ReadFile(filepath.Join(dir, "state.json")) // no Close: what a kill leaves
	if err != nil || !strings.Contains(string(state), "skill_hooks") {
		t.Fatalf("not on disk: %v", err)
	}
	_ = os.Remove(log)
	restart()
	want(crashSession, "after a restart", "pre")

	web := httptest.NewServer(h.srv.Handler())
	c := client.New(web.URL)
	made, err := c.CreateProjectSession(ctx, "agt_spawner", h.project)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CopyTranscript(ctx, crashSession, made.ID, []map[string]any{{"role": "user", "content": "hi"}}); err != nil {
		t.Fatal(err)
	}
	web.Close()

	// Leaving ends them for good, until the next use.
	for _, reason := range []string{"prompt_input_exit", "clear", "resume"} {
		h.end(crashSession, reason)
		want(crashSession, "after "+reason, "")
		restart()
		want(crashSession, "after "+reason+" and a restart", "")
		want(crashSession, "/guard", "pre once")
	}

	// A terminal that was killed told nothing: resuming says it. One that shows
	// the conversation still has them.
	restart()
	resume := map[string]string{SessionStartKey: "resume"}
	web = httptest.NewServer(h.srv.Handler())
	watching, leave := context.WithCancel(ctx)
	defer leave()
	stream, err := client.New(web.URL).StreamNotifications(watching, map[string]string{"terminal": "t1", "viewing": crashSession})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; len(h.srv.API.Viewed()) == 0 && i < 500; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	h.turn(crashSession, "resumed elsewhere", resume)
	want(crashSession, "here", "pre pre")
	leave()
	stream.Close()
	web.Close()
	restart()
	h.turn(crashSession, "resumed", resume)
	want(crashSession, "after the resume", "")
	want(made.ID, "in the copy", "pre")
}
