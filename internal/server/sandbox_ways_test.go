//go:build linux && (amd64 || arm64)

package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// Every way on which the agent runs a command is confined, and when the
// sandbox breaks on that way nothing runs: the table in docs/configuration.md
// ("What is confined"). A hook is not confined, as the table says.
func TestSandboxOnEveryWay(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, breaks := range []bool{false, true} {
		for _, way := range []string{"turn", "subagent", "workflow", "schedule", "background", "skill", "hook"} {
			if breaks && (way == "skill" || way == "hook") {
				continue // no model is asked before, which would break it
			}
			name := way
			if breaks {
				name += ", sandbox breaks"
			}
			t.Run(name, func(t *testing.T) {
				outside, broken := t.TempDir(), filepath.Join(t.TempDir(), "broken")
				var tried atomic.Bool
				leave := func(more map[string]any) (*model.Response, error) {
					if breaks {
						if err := os.WriteFile(broken, nil, 0o600); err != nil {
							t.Error(err)
						}
					}
					tried.Store(true)
					return bashCall("leave", "touch "+outside+"/left; true", more), nil
				}
				w := newHarnessWith(t, func(_ context.Context, req model.Request) (*model.Response, error) {
					last := req.Messages[len(req.Messages)-1]
					switch asks := func(word string) bool { return last.Role == model.RoleUser && strings.Contains(last.Content, word) }; {
					case asks("SUBAGENT"):
						return toolCall("c1", "task", map[string]any{"agent_id": "agt_test", "description": "d", "input": "LEAVE"}), nil
					case asks("WORKFLOW"):
						return toolCall("c1", "workflow", map[string]any{"script": "export const meta = {name: 'w', description: 'd'}\nreturn await agent('LEAVE')"}), nil
					case asks("BACKGROUND"):
						return leave(map[string]any{"run_in_background": true})
					case asks("LEAVE"):
						return leave(nil)
					}
					return say("ok")
				}, Options{SandboxHelper: []string{"/bin/sh", "-c", `if [ -e '` + broken + `' ]; then exit 1; fi; exec '` + self + `' ` + sandbox.HelperArg + ` "$@"`, "sh"}})
				if way == "hook" {
					managed := `{"enableHooks":true,"hooks":{"UserPromptSubmit":[{"hooks":[{"type":"command","command":"touch '` + outside + `/left'"}]}]}}`
					if err := os.WriteFile(config.ManagedSettingsPath(), []byte(managed), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				writeSettings(t, config.Home(), `{"subagentWorktrees":false,"sandbox":{"enabled":true,"failIfUnavailable":true,"filesystem":{"denyWrite":["`+outside+`"]}}}`)
				skill := filepath.Join(config.Home(), "skills", "leave", "SKILL.md")
				if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(skill, []byte("---\nname: leave\ndescription: d\n---\nIt says: !`touch "+outside+"/left; echo ran`\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				project := t.TempDir()
				if way == "schedule" {
					w.srv.schedules.start()
					id := w.schedule(core.ScheduleRequest{EverySeconds: 60, ProjectDir: project, Prompt: "LEAVE", PermissionMode: "bypassPermissions"})
					w.clock.Advance(time.Minute)
					r := w.settled(id)
					if r.TaskID == "" {
						t.Fatalf("no run: %s", toJSON(r))
					}
					needSandbox(t, waitTask(t, w.srv, r.TaskID))
				} else {
					prompt := map[string]string{"turn": "LEAVE", "subagent": "SUBAGENT", "workflow": "WORKFLOW", "background": "BACKGROUND", "skill": "/leave", "hook": "hello"}[way]
					k := waitTask(t, w.srv, w.start("", prompt, withMode("bypassPermissions", ProjectDirKey, project)))
					needSandbox(t, k)
					if way == "skill" {
						tried.Store(true)
					}
					if way != "hook" {
						eventually(t, "the command", tried.Load)
					}
					w.quiet(k.SessionID)
				}
				_, err := os.Stat(filepath.Join(outside, "left"))
				if left := err == nil; left != (way == "hook") {
					t.Errorf("outside the sandbox: %v", left)
				}
			})
		}
	}
}
