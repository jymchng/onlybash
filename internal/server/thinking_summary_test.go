package server

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

// showThinkingSummaries counts where a person watches, not for a program.
func TestThinkingSummariesOfRuns(t *testing.T) {
	var asked atomic.Bool
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		asked.Store(req.ThinkingSummary)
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
	for _, c := range []struct {
		user, shared string
		watched      bool
		want         bool
	}{
		{"{}", "{}", true, false},
		{`{"showThinkingSummaries":true}`, "{}", true, true},
		{`{"showThinkingSummaries":true}`, "{}", false, false},
		{`{"showThinkingSummaries":true}`, `{"showThinkingSummaries":false}`, true, false},
	} {
		write(config.SettingsPath(), c.user)
		write(filepath.Join(project, config.ProjectDir, config.SettingsFile), c.shared)
		md := withMode("bypassPermissions", ProjectDirKey, project)
		if !c.watched {
			delete(md, InteractiveKey)
		}
		waitTask(t, w.srv, w.start("", "go", md))
		if asked.Load() != c.want {
			t.Errorf("%+v: %v", c, asked.Load())
		}
	}
}
