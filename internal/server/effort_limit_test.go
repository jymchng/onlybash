package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// The rest of the ways to name a level that TestMaxEffortLevelHolds leaves
// out, and the places that a limit can stand in. Each way is tried without a
// limit too, so that the test sees the level arrive (card #539).
func TestNoWayAroundMaxEffortLevel(t *testing.T) {
	type start struct {
		w       *wakeHarness
		project string
		md      map[string]string // of a turn there that asks for no level
	}
	with := func(md map[string]string, more ...string) map[string]string {
		out := map[string]string{}
		for k, v := range md {
			out[k] = v
		}
		for i := 0; i < len(more); i += 2 {
			out[more[i]] = more[i+1]
		}
		return out
	}
	limits := map[string]func(t *testing.T, s *start){
		"none":       func(*testing.T, *start) {},
		"the user's": func(t *testing.T, _ *start) { writeSettings(t, config.Home(), `{"maxEffortLevel":"low"}`) },
		"the model's": func(t *testing.T, _ *start) {
			writeSettings(t, config.Home(), `{"modelSettings":{"fake-1":{"maxEffortLevel":"low"}}}`)
		},
		"a repository's, which the user's does not lift": func(t *testing.T, s *start) {
			writeSettings(t, config.Home(), `{"maxEffortLevel":"max"}`)
			writeSettings(t, filepath.Join(s.project, ".onlybash"), `{"maxEffortLevel":"low"}`)
		},
		"the user's, which a repository does not lift": func(t *testing.T, s *start) {
			writeSettings(t, config.Home(), `{"maxEffortLevel":"low"}`)
			writeSettings(t, filepath.Join(s.project, ".onlybash"), `{"maxEffortLevel":"max","modelSettings":{"fake-1":{"maxEffortLevel":"max"}}}`)
		},
		"managed": func(t *testing.T, _ *start) {
			if err := os.WriteFile(os.Getenv("ONLYBASH_MANAGED_SETTINGS"), []byte(`{"maxEffortLevel":"low"}`), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	ways := map[string]func(t *testing.T, s *start, level string){
		"a task of the API": func(t *testing.T, s *start, level string) {
			waitTask(t, s.w.srv, s.w.mustSubmit("", "PROBE", with(s.md, "effort", level)))
		},
		"the variable, for a subagent too": func(t *testing.T, s *start, level string) {
			parent := waitTask(t, s.w.srv, s.w.mustSubmit("", "PROBE", with(s.md, "effort", level, runtime.EffortFixedKey, "true")))
			if _, err := (&delegator{exec: s.w.srv.executor, parent: parent}).Delegate(t.Context(), "plain", "PROBE"); err != nil {
				t.Fatal(err)
			}
		},
		"a session that is started": func(t *testing.T, s *start, level string) {
			parent := waitTask(t, s.w.srv, s.w.mustSubmit("", "hello", s.md))
			sess, err := s.w.srv.Store.GetSession(t.Context(), parent.SessionID)
			if err != nil {
				t.Fatal(err)
			}
			res, err := (&spawner{exec: s.w.srv.executor, task: parent, session: sess}).Spawn(t.Context(), runtime.SpawnRequest{Prompt: "PROBE", Effort: level, ToolCallID: "call_1"})
			if err != nil {
				t.Fatal(err)
			}
			waitTask(t, s.w.srv, res.TaskID)
		},
	}
	for limit, set := range limits {
		for way, ask := range ways {
			for _, level := range []string{"max", "turbo"} {
				t.Run(way+"/"+limit+"/"+level, func(t *testing.T) {
					var mu sync.Mutex
					var asked []string
					s := &start{project: t.TempDir()}
					s.w = newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
						mu.Lock()
						defer mu.Unlock()
						if len(req.Tools) > 0 && strings.Contains(lastMessage(req), "PROBE") {
							asked = append(asked, req.Effort)
						}
						return answer("ok"), nil
					})
					s.md = map[string]string{ProjectDirKey: s.project}
					agent := filepath.Join(config.Home(), "agents", "plain.md")
					if err := os.MkdirAll(filepath.Dir(agent), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(agent, []byte("---\nname: plain\ndescription: d\n---\nLook."), 0o600); err != nil {
						t.Fatal(err)
					}
					set(t, s)
					ask(t, s, level)
					want := "low"
					if limit == "none" {
						want = level
					}
					mu.Lock()
					defer mu.Unlock()
					if len(asked) == 0 {
						t.Fatal("the model was not asked")
					}
					for _, got := range asked {
						if got != want {
							t.Errorf("asked at %q, want %q", asked, want)
						}
					}
				})
			}
		}
	}
}

// A limit of --settings counts as a file's, and does not lift one either.
func TestMaxEffortLevelOfTheSettingsFlag(t *testing.T) {
	for flag, c := range map[string][2]string{
		`{"maxEffortLevel":"low"}`: {`{}`, "low"},
		`{"maxEffortLevel":"max"}`: {`{"maxEffortLevel":"medium"}`, "medium"},
	} {
		t.Run(flag, func(t *testing.T) {
			asked := ""
			w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
				if len(req.Tools) > 0 {
					asked = req.Effort
				}
				return answer("ok"), nil
			})
			writeSettings(t, config.Home(), c[0])
			task := waitTask(t, w.srv, w.mustSubmit("", "hello", map[string]string{ProjectDirKey: t.TempDir(), "effort": "turbo", flagKey: flag}))
			if task.State != core.TaskCompleted || asked != c[1] {
				t.Errorf("%s %s: asked at %q, want %q", task.State, task.Error, asked, c[1])
			}
		})
	}
}
