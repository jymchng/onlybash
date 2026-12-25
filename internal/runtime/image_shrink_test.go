package runtime_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func widePNG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, 9000, 90))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A picture over the limits reaches the model smaller, whichever way it came,
// and the model reads what it was.
func TestLargePictureOnEachWay(t *testing.T) {
	t.Parallel()
	const was = "made smaller; it was 9000×90, "
	shot := model.ToolCall{ID: "c1", Name: "view_image", Arguments: `{"path":"shot.png"}`}
	server := model.ToolCall{ID: "c1", Name: "mcp__web__shot", Arguments: `{}`}
	for name, c := range map[string]struct {
		turns []*model.Response
		set   func(*testRun)
	}{
		"view_image": {[]*model.Response{toolTurn(shot), textTurn("done", model.Usage{})}, func(*testRun) {}},
		"@file":      {[]*model.Response{textTurn("done", model.Usage{})}, func(r *testRun) { r.cfg.FileMentions = []string{"shot.png"} }},
		"MCP server": {[]*model.Response{toolTurn(server), textTurn("done", model.Usage{})}, func(r *testRun) {
			r.cfg.ExternalTools = []runtime.ExternalTool{{Schema: model.ToolSchema{Name: server.Name, Parameters: map[string]any{"type": "object"}}, Server: "web", Tool: "shot",
				Call: func(ctx context.Context, _ json.RawMessage) (string, bool, error) {
					runtime.ShowPicture(ctx, widePNG(t))
					runtime.ShowPicture(ctx, []byte("no picture"))
					return "here", false, nil
				}}}
		}},
		"clipboard": {[]*model.Response{textTurn("done", model.Usage{})}, func(r *testRun) {
			r.cfg.StateDir = t.TempDir()
			ref, err := runtime.KeepImage(r.cfg.StateDir, widePNG(t))
			if err != nil {
				t.Fatal(err)
			}
			r.cfg.Images = []runtime.ImageRef{ref}
		}},
	} {
		run := newTestRun(t, c.turns...)
		if err := os.WriteFile(filepath.Join(run.workdir, "shot.png"), widePNG(t), 0o600); err != nil {
			t.Fatal(err)
		}
		run.engine = runtime.NewEngine(runtime.Options{})
		c.set(run)
		mustRun(t, run)
		msgs := run.script.requests[len(run.script.requests)-1].Messages
		last := msgs[len(msgs)-1]
		if len(last.Images) != 1 || !strings.Contains(last.Content, was) {
			t.Errorf("%s: %d images, %q", name, len(last.Images), last.Content)
		}
		if name == "MCP server" && !strings.Contains(last.Content, "not shown: not a picture") {
			t.Errorf("%s: %q", name, last.Content)
		}
	}
}

// A picture that the provider refuses for its size is taken out, for good,
// and the turn goes on.
func TestRefusedPictureIsTakenOut(t *testing.T) {
	t.Parallel()
	run := newTestRun(t)
	if err := os.WriteFile(filepath.Join(run.workdir, "shot.png"), widePNG(t), 0o600); err != nil {
		t.Fatal(err)
	}
	refused := fmt.Errorf("%w: messages.0.content.1.image.source.base64: image exceeds 5 MB maximum", model.ErrInvalidRequest)
	calls := 0
	run.cfg.FileMentions = []string{"shot.png"}
	run.cfg.Provider = providerFunc(func(_ context.Context, req model.Request) (*model.Response, error) {
		calls++
		for _, m := range req.Messages {
			if len(m.Images) > 0 {
				return nil, refused
			}
		}
		if !strings.Contains(req.Messages[0].Content, "the provider refused its size") {
			t.Errorf("the model reads %q", req.Messages[0].Content)
		}
		return textTurn("done", model.Usage{}), nil
	})
	if res := mustRun(t, run); res.Output != "done" || calls != 2 {
		t.Fatalf("%+v after %d requests", res, calls)
	}
	run.cfg.Prompt, run.cfg.FileMentions = "and now?", nil
	if mustRun(t, run); calls != 3 {
		t.Errorf("%d requests: it was sent again", calls)
	}
	// Without a picture the refusal ends the turn.
	run = newTestRun(t)
	run.cfg.Provider = providerFunc(func(context.Context, model.Request) (*model.Response, error) { return nil, refused })
	if _, err := run.engine.Run(t.Context(), run.cfg); err == nil {
		t.Error("no error")
	}
}
