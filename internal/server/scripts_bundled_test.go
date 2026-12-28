package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/skills"
	"github.com/jymchng/onlybash/internal/workflow/saved"
)

// A plugin's workflow is /PLUGIN:NAME, from an installed plugin and from
// --plugin-dir.
func TestPluginWorkflow(t *testing.T) {
	src := t.TempDir()
	for p, b := range map[string]string{
		".claude-plugin/plugin.json": `{"name":"acme","workflows":["./flows/","./README.md"]}`,
		"README.md":                  "x",
		"flows/count.js":             countScript,
		"workflows/not-named.js":     strings.Replace(countScript, "'count'", "'other'", 1),
	} {
		full := filepath.Join(src, filepath.FromSlash(p))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w := newWakeHarness(t, scriptModel(nil, echo))
	project := t.TempDir()
	run := func(md map[string]string) {
		t.Helper()
		md[ProjectDirKey] = project
		id := w.start("", "/acme:count x", md)
		task := waitTask(t, w.srv, id)
		if got := w.heard(task.SessionID); !strings.Contains(got, "RESULT agent a x+agent b x") {
			t.Fatalf("%s: %s", task.Error, got)
		}
	}
	md := map[string]string{"plugin_dirs": src}
	found, _, _, _ := w.srv.ext.forRun(context.Background(), project, md)
	sk, ok := skills.Find(found, "acme:count")
	if _, other := skills.Find(found, "acme:other"); !ok || other || sk.Scope != skills.ScopePlugin || !sk.Workflow {
		t.Fatalf("%+v", found)
	}
	run(withMode("bypassPermissions", "plugin_dirs", src))

	g, err := config.PluginStore().Prepare(context.Background(), src, "")
	if err != nil {
		t.Fatal(err)
	}
	if text := strings.Join(g.Text(), "\n"); !strings.Contains(text, "flows/count.js") || !strings.Contains(text, "README.md is not used") {
		t.Errorf("the review: %s", text)
	}
	if err := config.InstallPlugin(context.Background(), g, config.PluginScopeUser, ""); err != nil {
		t.Fatal(err)
	}
	run(withMode("bypassPermissions"))
}

func TestDeepResearchIsOffered(t *testing.T) {
	w := newWakeHarness(t, scriptModel(nil, echo))
	project := t.TempDir()
	offered := func() bool {
		found, _, _, _ := w.srv.ext.forRun(context.Background(), project, nil)
		sk, ok := skills.Find(found, "deep-research")
		return ok && sk.Enabled() && sk.Workflow && sk.Scope == skills.ScopeBundled
	}
	if !offered() {
		t.Fatal("not offered")
	}
	if err := os.MkdirAll(config.Home(), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, off := range []string{`{"webTools":false}`, `{"disableBundledSkills":true}`, `{"disableWorkflows":true}`, `{"skillOverrides":{"deep-research":"off"}}`} {
		if err := os.WriteFile(config.SettingsPath(), []byte(off), 0o600); err != nil {
			t.Fatal(err)
		}
		if offered() {
			t.Errorf("offered with %s", off)
		}
	}
	if err := os.WriteFile(config.SettingsPath(), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := w.start("", "/deep-research why?", withMode("manual", ProjectDirKey, project))
	q := w.asked(id).Questions[0]
	if !strings.Contains(q.Question, "Comes with OnlyBash") || !strings.Contains(q.Question, `Input: "why?"`) || len(q.Options) != 3 {
		t.Errorf("%+v", q)
	}
	w.answer(w.asked(id), q.Options[2].Label)
	waitTask(t, w.srv, id)
}

// The keyword counts for its prompt only, ultracode until it is off, which the
// model is told; in auto mode ultracode needs no first yes.
func TestUltracode(t *testing.T) {
	var mu sync.Mutex
	var last model.Request
	fn := scriptModel(map[string]any{"script": countScript}, echo)
	w := newWakeHarness(t, func(ctx context.Context, req model.Request) (*model.Response, error) {
		if !strings.HasPrefix(lastMessage(req), "AGENT") {
			mu.Lock()
			last = req
			mu.Unlock()
		}
		return fn(ctx, req)
	})
	ask := func(sid, text string, md map[string]string) (string, string, string) {
		t.Helper()
		task := waitTask(t, w.srv, w.start(sid, text, md))
		mu.Lock()
		defer mu.Unlock()
		m := last.Messages[len(last.Messages)-1]
		return task.SessionID, m.Content, m.Reminder
	}
	sid, text, reminder := ask("", "hello", withMode("manual", runtime.WorkflowKeywordKey, "true"))
	if !strings.Contains(text, "keyword ultracode") || strings.Contains(reminder, "Ultracode") {
		t.Errorf("%q, %q", text, reminder)
	}
	_, text, reminder = ask(sid, "again", withMode("manual", runtime.UltracodeKey, "true"))
	if strings.Contains(text, "ultracode") || !strings.Contains(reminder, "Ultracode is on") {
		t.Errorf("%q, %q", text, reminder)
	}
	if _, _, reminder = ask(sid, "more", withMode("manual")); !strings.Contains(reminder, "Ultracode is off now") {
		t.Errorf("%q", reminder)
	}
	id := w.start("", "go", withMode("auto", runtime.UltracodeKey, "true"))
	task := waitTask(t, w.srv, id)
	if n := w.questions(id); n != 0 || saved.AutoAllowed() {
		t.Errorf("%d questions, kept: %v", n, saved.AutoAllowed())
	}
	w.quiet(task.SessionID)
}
