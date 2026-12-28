package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/model"
)

// The allowed-tools of a skill with context: fork are for its subagent, and
// not for the conversation that started it.
func TestForkedSkillAllows(t *testing.T) {
	for _, c := range []struct {
		front string
		ran   bool
	}{{"allowed-tools: Bash(touch *)", true}, {"allowed-tools: Bash(mkdir *)", false}} {
		dir := filepath.ToSlash(t.TempDir())
		w, _ := forkSkillHarness(t, "background: false\n"+c.front, nil)
		writeSettings(t, config.Home(), `{"permissions":{"defaultMode":"manual"}}`)
		w.provider.fn = func(_ context.Context, req model.Request) (*model.Response, error) {
			if len(req.Messages) == 1 && strings.HasPrefix(req.Messages[0].Content, "Do what the") {
				return toolCall("c1", "bash", map[string]any{"command": "touch " + dir + "/RAN"}), nil
			}
			return answer("done"), nil
		}
		turn := waitTask(t, w.srv, w.mustSubmit("", "/probe loop", map[string]string{NoApprovalQueueKey: "true"}))
		if _, err := os.Stat(filepath.Join(dir, "RAN")); (err == nil) != c.ran {
			t.Errorf("%s: ran %t: %q %s", c.front, err == nil, turn.Result, turn.Error)
		}
	}
}
