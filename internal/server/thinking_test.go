package server

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

// alwaysThinkingEnabled false turns the model's thinking off, a conversation
// can say otherwise, and a subagent does as the conversation that started it.
func TestThinkingOfRuns(t *testing.T) {
	var mu sync.Mutex
	off := map[string]bool{}
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		first := req.Messages[0].Content
		who := first[strings.LastIndex(first, " ")+1:] // main1, child1
		mu.Lock()
		off[who] = req.NoThinking
		mu.Unlock()
		if last := lastMessage(req); last == "go "+who && strings.HasPrefix(who, "main") {
			return toolCall("t1", "task", map[string]any{"agent_id": "agt_test", "description": "d", "input": "go child" + who[4:]}), nil
		}
		return say("ok")
	})
	project := t.TempDir()
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range []struct {
		user, shared, said string
		off                bool
	}{
		{"{}", "{}", "", false},
		{`{"alwaysThinkingEnabled":false}`, "{}", "", true},
		{`{"alwaysThinkingEnabled":false}`, "{}", "on", false},
		{"{}", "{}", "off", true},
		{"{}", `{"alwaysThinkingEnabled":false}`, "", true},
		{`{"alwaysThinkingEnabled":false}`, `{"alwaysThinkingEnabled":true}`, "", true}, // a repository spends no more
	} {
		write(config.SettingsPath(), c.user)
		write(filepath.Join(project, config.ProjectDir, config.SettingsFile), c.shared)
		main, child := fmt.Sprintf("main%d", i), fmt.Sprintf("child%d", i)
		md := withMode("bypassPermissions", ProjectDirKey, project)
		if c.said != "" {
			md["thinking"] = c.said
		}
		waitTask(t, w.srv, w.start("", "go "+main, md))
		for range 1000 { // the child works on beside its parent
			mu.Lock()
			_, ok := off[child]
			mu.Unlock()
			if ok {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		mu.Lock()
		if m, ok := off[child]; !ok || m != c.off || off[main] != c.off {
			t.Errorf("%+v: thinking off %v", c, off)
		}
		mu.Unlock()
	}
}

// enableWorkflows false offers no workflows; true does not undo the other key.
func TestEnableWorkflows(t *testing.T) {
	t.Setenv("ONLYBASH_HOME", t.TempDir())
	t.Setenv("ONLYBASH_MANAGED_SETTINGS", filepath.Join(t.TempDir(), "managed.json"))
	project := t.TempDir()
	shared := filepath.Join(project, config.ProjectDir, config.SettingsFile)
	if err := os.MkdirAll(filepath.Dir(shared), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		user, shared string
		on           bool
	}{
		{`{}`, `{}`, true}, {`{"enableWorkflows":true}`, `{}`, true}, {`{"enableWorkflows":false}`, `{}`, false},
		{`{"enableWorkflows":true,"disableWorkflows":true}`, `{}`, false},
		{`{}`, `{"enableWorkflows":false}`, false}, {`{"enableWorkflows":false}`, `{"enableWorkflows":true}`, false},
	} {
		if err := os.WriteFile(config.SettingsPath(), []byte(c.user), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(shared, []byte(c.shared), 0o600); err != nil {
			t.Fatal(err)
		}
		if on, err := config.ReadSwitches(project, nil); err != nil || on.Workflows != c.on {
			t.Errorf("%+v: %v %v", c, on.Workflows, err)
		}
	}
}
