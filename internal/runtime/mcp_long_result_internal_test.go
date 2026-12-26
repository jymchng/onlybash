package runtime

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"
)

// A long result of a call in the background is in a file, and the notice says
// where. The agent hears the beginning.
func TestLongResultIsInAFile(t *testing.T) {
	t.Setenv(mcpBackgroundKey, "20")
	t.Setenv("MAX_MCP_OUTPUT_TOKENS", "")
	for name, c := range map[string]struct {
		size, max int
		file      bool
	}{
		"short":        {49_000, 0, false},
		"long":         {51_000, 0, true},
		"very long":    {300_000, 0, true},
		"allowed":      {150_000, 200_000, false},
		"over allowed": {250_000, 200_000, true},
	} {
		text := strings.Repeat("é23456789\n", c.size/10-1) + "the end.\n"
		cfg, s := mainConversation(), newSlowServer(func(ctx context.Context) (string, bool, error) {
			ShowPicture(ctx, pngHeader(3, 4, 8))
			return text, false, nil
		})
		s.max = c.max
		id, _ := callSlow(context.Background(), t, cfg, s).Data["shell_id"].(string)
		close(s.end)
		got := ended(t, cfg, id)
		if !strings.Contains(got, "view_image opens it") {
			t.Errorf("%s: the picture is not named: %.300q", name, got)
		}
		path := regexp.MustCompile(`are in (.+\.log); `).FindStringSubmatch(got)
		if !c.file {
			if path != nil || !strings.Contains(got, text) {
				t.Errorf("%s: %d bytes, starting %.300q", name, len(got), got)
			}
			continue
		}
		if path == nil || len(got) > 4000 || !strings.Contains(got, "é23456789\n") {
			t.Errorf("%s: %d bytes, starting %.300q", name, len(got), got)
			continue
		}
		if data, err := os.ReadFile(path[1]); err != nil || !strings.HasPrefix(string(data), text) {
			t.Errorf("%s: the file has %d of %d bytes, %v", name, len(data), len(text), err)
		}
	}
}
