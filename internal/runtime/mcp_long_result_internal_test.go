package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strings"
	"testing"
)

// A long result is in a file, and the agent hears where and the beginning,
// whether it waited for the call or the call went to the background.
func TestLongResultIsInAFile(t *testing.T) {
	for name, c := range map[string]struct {
		size, max     int
		tokens        string
		picture, fail bool
		noFolder      bool
		file          bool
	}{
		"short":                    {size: 49_000},
		"long":                     {size: 51_000, file: true},
		"very long":                {size: 300_000, file: true},
		"allowed":                  {size: 150_000, max: 200_000},
		"over allowed":             {size: 250_000, max: 200_000, file: true},
		"over the tokens":          {size: 9_000, tokens: "2000", file: true},
		"many tokens":              {size: 51_000, tokens: "99000", file: true},
		"allowed over the tokens":  {size: 9_000, max: 20_000, tokens: "2000"},
		"the same, with a picture": {size: 9_000, max: 20_000, tokens: "2000", picture: true, file: true},
		"long with a picture":      {size: 51_000, picture: true, file: true},
		"a failure":                {size: 51_000, fail: true, file: true},
		"no folder":                {size: 51_000, noFolder: true},
	} {
		for _, away := range []bool{true, false} {
			name := fmt.Sprintf("%s, in the background: %t", name, away)
			t.Setenv(mcpBackgroundKey, map[bool]string{true: "20", false: "0"}[away])
			t.Setenv("MAX_MCP_OUTPUT_TOKENS", c.tokens)
			text := strings.Repeat("é23456789\n", c.size/10-1) + "the end.\n"
			cfg, s := mainConversation(), newSlowServer(func(ctx context.Context) (string, bool, error) {
				if c.picture {
					ShowPicture(ctx, encoded(t, quarters(3, 4), "png"))
				}
				return text, c.fail, nil
			})
			s.max = c.max
			ws := &Workspace{Workspace: t.TempDir(), Memory: filepath.Join(t.TempDir(), "memory")}
			if c.noFolder {
				if err := os.WriteFile(toolOutputDir(ws), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if !away {
				close(s.end)
			}
			res := NewEngine(Options{}).externalTool(cfg, ws, s.tool()).exec(context.Background(), json.RawMessage(`{}`))
			got, _ := res.Data["content"].(string)
			if c.fail {
				got, _ = res.Data["error"].(string)
			}
			if away {
				id, _ := res.Data["shell_id"].(string)
				close(s.end)
				got = ended(t, cfg, id)
			} else if res.IsError != c.fail {
				t.Errorf("%s: %+v", name, res.Data)
			}
			if c.picture && away && !strings.Contains(got, "view_image opens it") || c.picture && !away && len(res.images) != 1 {
				t.Errorf("%s: no picture: %.300q", name, got)
			}
			path := regexp.MustCompile(` are in (.+\.log); `).FindStringSubmatch(got)
			switch {
			case c.noFolder:
				if path != nil || !strings.Contains(got, "could not be kept") || len(got) < 40_000 || len(got) > 110_000 {
					t.Errorf("%s: %d bytes, %.200q", name, len(got), got)
				}
			case !c.file:
				if path != nil || !strings.Contains(got, text) {
					t.Errorf("%s: %d bytes, %.200q", name, len(got), got)
				}
			case path == nil || len(got) > 4000 || !strings.Contains(got, "é23456789\n"):
				t.Errorf("%s: %d bytes, %.200q", name, len(got), got)
			default:
				if data, err := os.ReadFile(path[1]); err != nil || string(data) != text {
					t.Errorf("%s: the file has %d of %d bytes, %v", name, len(data), len(text), err)
				}
				if info, err := os.Stat(path[1]); err == nil && goruntime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
					t.Errorf("%s: %v", name, info.Mode())
				}
				if n, _ := filepath.Glob(filepath.Join(toolOutputDir(ws), "*.log")); len(n) != 1 {
					t.Errorf("%s: %q", name, n)
				}
			}
		}
	}
}
