package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/hooks"
)

// keysHome is a home folder with a made-up key. No command here runs: the
// tests call the permission check itself.
func keysHome(t *testing.T) (home, project string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	project = filepath.Join(home, "work", "app")
	for _, f := range []string{".onlybash/auth.json", ".onlybash/settings.json", "work/app/a.go", "work/app/auth.json", "notes.txt"} {
		p := filepath.Join(home, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("sk-made-up"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(filepath.Join(home, ".onlybash", "auth.json"), filepath.Join(project, "hard")); err != nil {
		t.Fatal(err)
	}
	for to, from := range map[string]string{"link": ".onlybash/auth.json", "folder": ".onlybash"} {
		if err := os.Symlink(filepath.Join(home, filepath.FromSlash(from)), filepath.Join(project, to)); err != nil {
			t.Skip(err)
		}
	}
	return home, project
}

func keysRun(t *testing.T, mode core.PermissionMode, workspace, tool, detail, answer string, set func(*Config)) (why string, asked []core.Question) {
	t.Helper()
	cfg := &Config{
		Workspace: workspace, Task: &core.Task{ID: "tsk_1", Metadata: map[string]string{}},
		Session: &core.Session{ID: "ses_1"}, Modes: NewModes(),
		Ask: func(_ context.Context, qs []core.Question) (map[string]string, error) {
			asked = append(asked, qs...)
			if answer == "" {
				return nil, ErrDeclined
			}
			return map[string]string{qs[0].Question: answer}, nil
		},
	}
	cfg.Execution.PermissionMode = mode
	if set != nil {
		set(cfg)
	}
	e := NewEngine(Options{})
	var r *toolResult
	if tool == "bash" {
		_, r = e.permitCommand(t.Context(), cfg, detail, true, &Workspace{Workspace: workspace})
	} else {
		r = e.permitRead(t.Context(), cfg, tool, detail)
	}
	if r != nil {
		why, _ = r.Data["error"].(string)
	}
	return why, asked
}

func TestOwnKeysPerMode(t *testing.T) {
	home, project := keysHome(t)
	for _, mode := range []core.PermissionMode{core.PermManual, core.PermAcceptEdits, core.PermPlan, core.PermAuto, core.PermBypass, core.PermDontAsk} {
		for _, in := range []string{home, project} {
			for tool, detail := range map[string]string{"bash": "cat ~/.onlybash/auth.json", "read": filepath.Join(home, ".onlybash", "auth.json")} {
				for name, set := range map[string]func(*Config){
					"plain":       func(*Config) {},
					"allow rule":  func(cfg *Config) { cfg.Rules = &PermissionRules{Allow: []string{"Bash", "Bash(cat *)", "Read"}} },
					"sandbox":     func(cfg *Config) { cfg.Sandbox = &SandboxInfo{AutoAllow: true} },
					"home added":  func(cfg *Config) { cfg.ExtraDirs = []string{home} },
					"a subagent":  func(cfg *Config) { cfg.Task.ParentTaskID = "tsk_0" },
					"allow hooks": func(cfg *Config) { cfg.Hooks = allowHooks{hooks.Allow} },
				} {
					asks := mode != core.PermDontAsk
					why, asked := keysRun(t, mode, in, tool, detail, approveOnce, set)
					if (why == "") != asks || (len(asked) == 1) != asks {
						t.Errorf("%s, %s, %s in %s: refused %q, asked %d", mode, name, tool, in, why, len(asked))
					}
					if why, _ := keysRun(t, mode, in, tool, detail, "", set); why == "" {
						t.Errorf("%s, %s, %s: esc approved it", mode, name, tool)
					}
					// -p, and a session in the background.
					if why, _ := keysRun(t, mode, in, tool, detail, approveOnce, func(cfg *Config) { set(cfg); cfg.Ask = nil }); why == "" {
						t.Errorf("%s, %s, %s: nobody was asked, and it may run", mode, name, tool)
					}
					why, asked = keysRun(t, mode, in, tool, detail, approveOnce, func(cfg *Config) { set(cfg); cfg.Task.Metadata[UnattendedKey] = "true" })
					if why == "" || len(asked) > 0 {
						t.Errorf("%s, %s, %s in the background: %q, asked %d", mode, name, tool, why, len(asked))
					}
				}
			}
		}
	}
}

func TestOwnKeysMentioned(t *testing.T) {
	home, _ := keysHome(t)
	asked := 0
	cfg := &Config{Workspace: home, Task: &core.Task{Metadata: map[string]string{}}, Modes: NewModes(),
		Ask: func(context.Context, []core.Question) (map[string]string, error) { asked++; return nil, ErrDeclined }}
	_, text, why, _ := NewEngine(Options{}).mentionFile(t.Context(), cfg, &Workspace{Workspace: home}, ".onlybash/auth.json", filepath.Join(home, ".onlybash", "auth.json"), nil, true)
	if asked != 1 || why == "" || strings.Contains(text, "made-up") {
		t.Errorf("asked %d, %q, %q", asked, why, text)
	}
}
