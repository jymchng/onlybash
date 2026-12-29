package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
)

// world is a private home, OnlyBash folder and project.
type world struct {
	t             *testing.T
	home, project string
}

func newWorld(t *testing.T) world {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test hooks are shell scripts")
	}
	return anyWorld(t)
}

// anyWorld is newWorld for hooks that are no scripts.
func anyWorld(t *testing.T) world {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ONLYBASH_HOME", filepath.Join(home, ".onlybash"))
	t.Setenv("ONLYBASH_CONFIG_DIR", "")
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(home, "etc", "managed.json"))
	return world{t: t, home: home, project: filepath.Join(home, "app")}
}

func (w world) write(path, body string) string {
	w.t.Helper()
	if !filepath.IsAbs(path) {
		path = filepath.Join(w.project, path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		w.t.Fatal(err)
	}
	return path
}

// hook is a settings document with one hook, given as its JSON fields.
func hook(event, matcher, fields string) string {
	m, _ := json.Marshal(matcher)
	return `{"hooks":{"` + event + `":[{"matcher":` + string(m) + `,"hooks":[{"type":"command",` + fields + `}]}]}}`
}

func command(cmd string) string {
	b, _ := json.Marshal(cmd)
	return `"command":` + string(b)
}

func (w world) approve(scope string) {
	w.t.Helper()
	for _, src := range Load(w.project, nil).Sources {
		if src.Scope == scope {
			if err := Decide(src, Approved); err != nil {
				w.t.Fatal(err)
			}
			return
		}
	}
	w.t.Fatalf("no %s hooks", scope)
}

func (w world) source(scope string) Source {
	w.t.Helper()
	for _, src := range Load(w.project, nil).Sources {
		if src.Scope == scope {
			return src
		}
	}
	w.t.Fatalf("no %s hooks", scope)
	return Source{}
}

// ready writes one project hook, approves it and returns its runner.
func (w world) ready(settings string) *Runner {
	w.t.Helper()
	w.write(".onlybash/settings.json", settings)
	w.approve(config.ScopeProject)
	return NewRunner(Load(w.project, nil), w.project, nil)
}

// log collects emitted events.
type log struct {
	mu     sync.Mutex
	kinds  []string
	events []map[string]any
}

func (l *log) emit(kind string, data map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.kinds, l.events = append(l.kinds, kind), append(l.events, data)
}

func (l *log) outcome() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.kinds) - 1; i >= 0; i-- {
		if l.kinds[i] == "hook.finished" {
			s, _ := l.events[i]["outcome"].(string)
			return s
		}
	}
	return ""
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
