package runtime_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func writePNG(t *testing.T, path string, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// S73-2: with the default tools, view_image shows an image to the model, now
// and in a later run, even when the file has changed since.
func TestViewImage(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "view_image", map[string]any{"path": "shot.png"}), call("c2", "view_image", map[string]any{"path": "shot.png"})),
		textTurn("a grey box", model.Usage{InputTokens: 1, OutputTokens: 1}),
		textTurn("still grey", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	run.engine = runtime.NewEngine(runtime.Options{})
	state := t.TempDir()
	run.cfg.StateDir, run.cfg.TranscriptPath = state, filepath.Join(state, "memory", "transcript.json")
	shot := filepath.Join(run.workdir, "shot.png")
	writePNG(t, shot, 40, 30)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shot, []byte("gone"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	for i, req := range run.script.requests[1:] {
		n := 0
		for _, m := range req.Messages {
			for _, img := range m.Images {
				if n++; img.MediaType != "image/png" || len(img.Data) < 40 || !strings.Contains(m.Content, "image/png, 40×30") {
					t.Errorf("request %d: %s with %v", i+1, m.Content, img)
				}
			}
		}
		if n != 2 {
			t.Errorf("request %d has %d images, want 2", i+1, n)
		}
	}
	files, _ := os.ReadDir(filepath.Join(state, "images"))
	if len(files) != 1 || len(files[0].Name()) != 64 {
		t.Errorf("images folder: %v", files)
	}
	data, _ := os.ReadFile(run.cfg.TranscriptPath)
	events, _ := json.Marshal(run.events)
	for name, b := range map[string][]byte{"transcript": data, "events": events} {
		if bytes.Contains(b, []byte("iVBOR")) {
			t.Errorf("the %s holds the data", name)
		}
	}
	if end := run.eventOfType("tool.end"); end == nil || !strings.HasPrefix(end.Data["summary"].(string), "Viewed image shot.png (image/png, 40×30, ") {
		t.Errorf("tool.end: %+v", end)
	}
}

// What the rules refuse comes before anything about the image is said.
func TestViewImageRefused(t *testing.T) {
	t.Parallel()
	run := newTestRun(t)
	out := t.TempDir()
	writePNG(t, filepath.Join(out, "out.png"), 71, 73)
	writePNG(t, filepath.Join(run.workdir, "secret.png"), 71, 73)
	if err := os.WriteFile(filepath.Join(run.workdir, "notes.png"), []byte("only text"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run.workdir, "huge.png"), make([]byte, runtime.MaxPictureBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ path, want string }{
		{filepath.Join(out, "out.png"), "must be relative to the workspace"},
		{"../" + filepath.Base(out) + "/out.png", "escapes the workspace"},
		{"secret.png", "denied by the rule"},
		{"notes.png", "not a PNG, JPEG, GIF or WebP image"},
		{"huge.png", "33554433 bytes and the limit is 33554432"},
		{".", "is a directory"},
		{"none.png", "does not exist"},
	}
	if goruntime.GOOS != "windows" { // links need a privilege there
		for link, to := range map[string]string{"way-out.png": filepath.Join(out, "out.png"), "alias.png": "secret.png"} {
			if err := os.Symlink(to, filepath.Join(run.workdir, link)); err != nil {
				t.Fatal(err)
			}
		}
		cases = append(cases, []struct{ path, want string }{{"way-out.png", "via symlink"}, {"alias.png", "denied by the rule"}}...)
	}
	var calls []model.ToolCall
	for i, c := range cases {
		calls = append(calls, call(string(rune('a'+i)), "view_image", map[string]any{"path": c.path}))
	}
	run.script.turns = []*model.Response{toolTurn(calls...), textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1})}
	run.engine = runtime.NewEngine(runtime.Options{})
	run.cfg.Rules = &runtime.PermissionRules{Deny: []string{"Read(./secret.png)"}}
	run.cfg.Execution.PermissionMode = core.PermBypass
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	msgs := run.script.requests[1].Messages
	msgs = msgs[len(msgs)-len(cases):]
	for i, c := range cases {
		m := msgs[i]
		if len(m.Images) != 0 || !strings.Contains(m.Content, c.want) || strings.Contains(m.Content, "71×73") {
			t.Errorf("%s: %s, want %q", c.path, m.Content, c.want)
		}
	}
}

// A conversation of images that no longer fits is compacted: the summary is
// asked for in text, and the images leave with the entries they belong to.
func TestCompactDropsImages(t *testing.T) {
	t.Parallel()
	run := newTestRun(t,
		toolTurn(call("c1", "view_image", map[string]any{"path": "a.png"})),
		textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}),
	)
	run.engine = runtime.NewEngine(runtime.Options{})
	writePNG(t, filepath.Join(run.workdir, "a.png"), 2000, 2000)
	if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
		t.Fatal(err)
	}
	tr := runtime.NewTranscript(run.cfg.TranscriptPath)
	if err := tr.Load(); err != nil {
		t.Fatal(err)
	}
	complete := func(_ context.Context, req model.Request) (*model.Response, error) {
		for _, m := range req.Messages {
			if len(m.Images) > 0 || !strings.Contains(m.Content, "image/png, 2000×2000") {
				t.Errorf("the summary request: %v", m)
			}
		}
		// Longer than the text it replaces, but far smaller than the image.
		return textTurn("<summary>"+strings.Repeat("word ", 400)+"</summary>", model.Usage{}), nil
	}
	res, err := runtime.Compact(context.Background(), complete, "m", tr, runtime.CompactManual, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.TokensBefore < 4784 || res.TokensAfter > 1000 || tr.ImageBytes() != 0 {
		t.Errorf("%d tokens before, %d after, %d for images", res.TokensBefore, res.TokensAfter, tr.ImageBytes())
	}
}

// view_image is Claude Code's Read for the rules, --tools and agent files;
// its own name works too.
func TestViewImageIsRead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name          string
		rules         *runtime.PermissionRules
		meta          map[string]string
		offered, sees bool
	}{
		{name: "no rules", offered: true, sees: true},
		{name: "deny Read", rules: &runtime.PermissionRules{Deny: []string{"Read"}}},
		{name: "deny read, as an agent file writes it", rules: &runtime.PermissionRules{Deny: []string{"read"}}},
		{name: "deny view_image", rules: &runtime.PermissionRules{Deny: []string{"view_image"}}},
		{name: "deny Read(*.png)", rules: &runtime.PermissionRules{Deny: []string{"Read(*.png)"}}, offered: true},
		{name: "deny view_image(*.png)", rules: &runtime.PermissionRules{Deny: []string{"view_image(*.png)"}}, offered: true},
		{name: "deny another path", rules: &runtime.PermissionRules{Deny: []string{"Read(*.jpg)"}}, offered: true, sees: true},
		{name: "deny Edit", rules: &runtime.PermissionRules{Deny: []string{"Edit(*.png)"}}, offered: true, sees: true},
		{name: "ask, with nobody there", rules: &runtime.PermissionRules{Ask: []string{"Read(*.png)"}}, offered: true},
		{name: "--tools Read", meta: map[string]string{"tools": "Read"}, offered: true, sees: true},
		{name: "--tools view_image", meta: map[string]string{"tools": "view_image"}, offered: true, sees: true},
		{name: "--tools Bash", meta: map[string]string{"tools": "Bash"}},
		{name: "agent file with Read", meta: map[string]string{runtime.AgentToolsKey: "read,bash"}, offered: true, sees: true},
		{name: "agent file without", meta: map[string]string{runtime.AgentToolsKey: "bash"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			run := newTestRun(t, toolTurn(call("c1", "view_image", map[string]any{"path": "a.png"})), textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
			run.engine = runtime.NewEngine(runtime.Options{})
			run.cfg.Rules, run.cfg.Task.Metadata = c.rules, c.meta
			writePNG(t, filepath.Join(run.workdir, "a.png"), 9, 9)
			if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
				t.Fatal(err)
			}
			offered := false
			for _, s := range run.script.requests[0].Tools {
				offered = offered || s.Name == "view_image"
			}
			last := run.script.requests[1].Messages
			if m := last[len(last)-1]; offered != c.offered || (len(m.Images) == 1) != c.sees {
				t.Errorf("offered %v, %d images: %s", offered, len(m.Images), m.Content)
			}
		})
	}
}

// guarded is an executor whose sandbox hides one folder.
type guarded struct {
	fakeExecutor
	hidden string
}

func (g *guarded) CheckHostFile(path string, _ bool) error {
	if real, err := filepath.EvalSymlinks(path); err == nil && strings.HasPrefix(real, g.hidden) {
		return errors.New("the sandbox hides it")
	}
	return nil
}
func (g *guarded) ReadHostFile(path string) ([]byte, error) { return os.ReadFile(path) }
func (g *guarded) WriteHostFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

// S73-3: an image outside the project opens when the person named that very
// file. Rules, the sandbox and links hold as for a file of the project.
func TestViewImageThePersonNamed(t *testing.T) {
	t.Parallel()
	out, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(out, name) }
	for _, dir := range []string{"hidden", "private"} {
		if err := os.Mkdir(at(dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"shot.png", "other.png", "10.00\u202fAM.png", "hidden/a.png", "private/a.png"} {
		writePNG(t, at(name), 77, 77)
	}
	if err := os.WriteFile(at("notes.png"), []byte("only text"), 0o644); err != nil {
		t.Fatal(err)
	}
	type testCase struct {
		name, named, open, want string // want "": it is shown
		tool                    string
	}
	cases := []testCase{
		{name: "named", named: at("shot.png"), open: at("shot.png")},
		{name: "written another way", named: at("shot.png"), open: out + "/private/../shot.png"},
		{name: "a macOS screenshot", named: at("10.00\u202fAM.png"), open: at("10.00 AM.png")},
		{name: "another file", named: at("shot.png"), open: at("other.png"), want: "names it by its full path"},
		{name: "a file in a named folder", named: out, open: at("shot.png"), want: "names it by its full path"},
		{name: "a named folder", named: out, open: out, want: "is a directory"},
		{name: "not an image", named: at("notes.png"), open: at("notes.png"), want: "not a PNG"},
		{name: "a deny rule", named: at("private/a.png"), open: at("private/a.png"), want: "denied by the rule"},
		{name: "hidden by the sandbox", named: at("hidden/a.png"), open: at("hidden/a.png"), want: "the sandbox hides it"},
		{name: "on the network", named: "/net/host/a.png", open: "/net/host/a.png", want: "on the network"},
		{name: "with read", named: at("shot.png"), open: at("shot.png"), tool: "read", want: "relative to the workspace"},
	}
	if goruntime.GOOS != "windows" { // links need a privilege there
		for link, to := range map[string]string{"link.png": "other.png", "hop": "private"} {
			if err := os.Symlink(at(to), at(link)); err != nil {
				t.Fatal(err)
			}
		}
		cases = append(cases,
			testCase{name: "a link", named: at("link.png"), open: at("link.png"), want: "it is a link"},
			testCase{name: "a deny rule for where a folder leads", named: at("hop/a.png"), open: at("hop/a.png"), want: "denied by the rule"},
			testCase{name: "a link out of the project", named: "PROJECT/out/shot.png", open: "PROJECT/out/shot.png", want: "via symlink"},
		)
	}
	cases = append(cases, testCase{name: "in the project", named: "PROJECT/in.png", open: "PROJECT/in.png"})
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if c.tool == "" {
				c.tool = "view_image"
			}
			run := newTestRun(t)
			in := func(p string) string { return filepath.FromSlash(strings.Replace(p, "PROJECT", run.workdir, 1)) }
			writePNG(t, filepath.Join(run.workdir, "in.png"), 9, 9)
			if goruntime.GOOS != "windows" {
				if err := os.Symlink(out, filepath.Join(run.workdir, "out")); err != nil {
					t.Fatal(err)
				}
			}
			run.script.turns = []*model.Response{toolTurn(call("c1", c.tool, map[string]any{"path": in(c.open)})), textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1})}
			run.engine = runtime.NewEngine(runtime.Options{FileTools: c.tool == "read"})
			run.cfg.Executor = &guarded{hidden: at("hidden")}
			run.cfg.NamedFiles = []string{in(c.named)}
			run.cfg.Rules = &runtime.PermissionRules{Deny: []string{"Read(/" + filepath.ToSlash(at("private")) + "/**)"}}
			if goruntime.GOOS == "windows" {
				run.cfg.Rules.Deny = []string{"Read(//" + filepath.ToSlash(at("private")) + "/**)"}
			}
			run.cfg.Execution.PermissionMode = core.PermBypass
			if _, err := run.engine.Run(context.Background(), run.cfg); err != nil {
				t.Fatal(err)
			}
			msgs := run.script.requests[1].Messages
			m := msgs[len(msgs)-1]
			if c.want == "" && len(m.Images) != 1 || c.want != "" && (len(m.Images) != 0 || !strings.Contains(m.Content, c.want) || strings.Contains(m.Content, "77×77")) {
				t.Errorf("%d images: %s, want %q", len(m.Images), m.Content, c.want)
			}
		})
	}
}
