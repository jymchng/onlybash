package runtime_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
	"github.com/jymchng/onlybash/internal/sandbox"
)

// pages stands in for pdftoppm: a JPEG for each page of the range, one after
// the other.
type pages struct {
	fakeExecutor
	asked []sandbox.ExecRequest
	code  int
}

func (p *pages) Exec(_ context.Context, req sandbox.ExecRequest) (*sandbox.ExecResult, error) {
	p.asked = append(p.asked, req)
	var first, last int
	_, args, _ := strings.Cut(req.Command, `exec "$d/pdftoppm" `)
	if _, err := fmt.Sscanf(args, "-f %d -l %d -scale-to 1568 -jpeg -", &first, &last); err != nil {
		return nil, fmt.Errorf("%s: %w", req.Command, err)
	}
	var b bytes.Buffer
	for i := first; i <= last && p.code == 0; i++ {
		if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 100+i, 50)), nil); err != nil {
			return nil, err
		}
	}
	return &sandbox.ExecResult{Stdout: b.String(), ExitCode: p.code}, nil
}

type anthropicFake struct{ *fakeProvider }

func (anthropicFake) Name() string { return "anthropic" }

// pdf is a file with n pages as countPages sees it; packed has them in a
// compressed object stream, as LaTeX and Word write them.
func pdf(n int, packed bool) string {
	list := "<</Type/Pages/Count 1>>" + strings.Repeat("<</Type /Page/Parent 2 0 R>>\n", n)
	if packed {
		var z bytes.Buffer
		w, _ := zlib.NewWriterLevel(&z, zlib.NoCompression) // the names stand there in plain, too
		_, _ = w.Write([]byte(list))
		_ = w.Close()
		list = "<</Type/ObjStm/Filter/FlateDecode>>\nstream\r\n" + z.String() + "\nendstream"
	}
	return "%PDF-1.7\n" + list
}

// view runs one view_image call and returns its result and the images the
// model got with it.
func view(t *testing.T, tr *testRun, args map[string]any) (map[string]any, []model.Image) {
	t.Helper()
	tr.script.turns = append(tr.script.turns, toolTurn(call("c1", "view_image", args)), textTurn("ok", model.Usage{InputTokens: 1, OutputTokens: 1}))
	if _, err := tr.engine.Run(context.Background(), tr.cfg); err != nil {
		t.Fatal(err)
	}
	msgs := tr.script.requests[len(tr.script.requests)-1].Messages
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == model.RoleTool {
			out := map[string]any{}
			if err := json.Unmarshal([]byte(msgs[i].Content), &out); err != nil {
				t.Fatalf("%v: %s", err, msgs[i].Content)
			}
			return out, msgs[i].Images
		}
	}
	t.Fatal("no result")
	return nil, nil
}

func viewRun(t *testing.T) (*testRun, *pages) {
	tr, ex := newMentionRun(t), &pages{}
	tr.engine, tr.cfg.Executor = runtime.NewEngine(runtime.Options{}), ex
	tr.cfg.StateDir = t.TempDir()
	tr.cfg.TranscriptPath = filepath.Join(tr.cfg.StateDir, "memory", "transcript.json")
	return tr, ex
}

// Card P17: a short PDF goes whole to Anthropic's API; else its pages are drawn.
func TestViewPDF(t *testing.T) {
	tr, ex := viewRun(t)
	put(t, filepath.Join(tr.workdir, "short.pdf"), pdf(3, true))
	put(t, filepath.Join(tr.workdir, "long.pdf"), pdf(23, false))
	put(t, filepath.Join(tr.workdir, "odd.pdf"), pdf(0, false))
	put(t, filepath.Join(tr.workdir, "text.pdf"), "only text")
	for _, c := range []struct {
		path, pages string
		shown       string // or the error
		images      int
	}{
		{"short.pdf", "", "pages 1-3 of 3", 3},
		{"long.pdf", "2-5", "pages 2-5 of 23", 4},
		{"long.pdf", "4-23", "pages 4-23 of 23", 20}, // all of them, though others were shown before
		{"odd.pdf", "7", "page 7, page count unknown", 1},
		{"long.pdf", "", "it has 23 pages; open a part", 0},
		{"odd.pdf", "", "page count is unknown", 0},
		{"long.pdf", "1-21", "more than 20", 0},
		{"long.pdf", "6,9,15", "one page or one range", 0},
		{"long.pdf", "5-2", "one page or one range", 0},
		{"text.pdf", "", "read other files with bash", 0},
	} {
		out, images := view(t, tr, map[string]any{"path": c.path, "pages": c.pages})
		if got := fmt.Sprint(out["shown"], out["error"]); !strings.Contains(got, c.shown) || len(images) != c.images {
			t.Errorf("%s %q: %s with %d images", c.path, c.pages, got, len(images))
		}
		for _, img := range images {
			if img.MediaType != "image/jpeg" {
				t.Errorf("%s: %v", c.path, img)
			}
		}
	}
	if ex.asked[0].Stdin != pdf(3, true) || ex.asked[0].Unsandboxed {
		t.Errorf("%+v", ex.asked[0])
	}
	if end := tr.eventOfType("tool.end"); end == nil || end.Data["summary"] != "Read short.pdf (pages 1-3 of 3)" {
		t.Errorf("%+v", end)
	}
	ex.code = 127
	if out, _ := view(t, tr, map[string]any{"path": "long.pdf", "pages": "1"}); !strings.Contains(fmt.Sprint(out["error"]), "pdftoppm is not installed") {
		t.Errorf("%v", out)
	}

	tr.cfg.Provider, ex.asked = anthropicFake{tr.script}, nil
	out, images := view(t, tr, map[string]any{"path": "short.pdf"})
	if len(images) != 1 || images[0].MediaType != model.PDFType || !strings.HasPrefix(fmt.Sprint(out["shown"]), "3 pages, ") || len(ex.asked) != 0 {
		t.Errorf("%v %v", out, images)
	}
}

// The program comes from PATH, but never out of the project.
func TestDrawnByWhatIsInstalled(t *testing.T) {
	if goruntime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	tr, _ := viewRun(t)
	put(t, filepath.Join(tr.workdir, "a.pdf"), pdf(1, false))
	put(t, filepath.Join(tr.workdir, ".git", "HEAD"), "")
	page := filepath.Join(t.TempDir(), "page.jpg")
	var b bytes.Buffer
	_ = jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 9, 9)), nil)
	put(t, page, b.String())
	outside, inside := t.TempDir(), filepath.Join(tr.workdir, "bin")
	for _, dir := range []string{outside, inside} {
		put(t, filepath.Join(dir, "pdftoppm"), "#!/bin/sh\ncat >/dev/null\ncat '"+page+"'\n")
		if err := os.Chmod(filepath.Join(dir, "pdftoppm"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(tr.workdir, "sub")
	put(t, filepath.Join(sub, "a.pdf"), pdf(1, false))
	path := os.Getenv("PATH")
	for _, c := range []struct{ first, dir, want string }{
		{outside, tr.workdir, "page 1 of 1"},
		{inside, tr.workdir, "a file of the project"},
		{"bin", tr.workdir, "a file of the project"},
		{inside, sub, "a file of the project"},
	} {
		t.Setenv("PATH", c.first+":"+path)
		tr.cfg.Workspace = c.dir
		tr.cfg.Executor = sandbox.NewLocal(sandbox.Policy{Workspace: c.dir, Inherit: true})
		if out, _ := view(t, tr, map[string]any{"path": "a.pdf"}); !strings.Contains(fmt.Sprint(out["shown"], out["error"]), c.want) {
			t.Errorf("%s in %s: %v", c.first, c.dir, out)
		}
	}
}

// A notebook: cells, outputs, pictures, a part of it, and one with a byte
// order mark, null outputs and an error without a traceback.
func TestViewNotebook(t *testing.T) {
	tr, _ := viewRun(t)
	shot := base64.StdEncoding.EncodeToString(writePNG(t, filepath.Join(t.TempDir(), "x.png"), 40, 30))
	put(t, filepath.Join(tr.workdir, "a.ipynb"), "\ufeff"+`{"cells":[
{"cell_type":"markdown","source":["# Sales\n","by month"]},
{"cell_type":"code","source":"plot()","outputs":[{"output_type":"display_data","data":{"image/png":["`+shot[:20]+`\n","`+shot[20:]+`"],"text/plain":"<Figure>","application/json":{"a":1}}}]},
{"cell_type":"code","source":"1/0","outputs":[{"output_type":"error","ename":"ZeroDivisionError","evalue":"division by zero"},{"output_type":"stream","text":["\u001b[31mred\u001b[0m\n"]},{"output_type":"new_kind"}]},
{"cell_type":"code","source":"pass","outputs":null}],"nbformat":4}`)
	out, images := view(t, tr, map[string]any{"path": "a.ipynb"})
	text := fmt.Sprint(out["content"])
	for _, want := range []string{"## Cell 1 (markdown)\n# Sales\nby month\n", "[picture 1: image/png, 40×30", "<Figure>", "ZeroDivisionError: division by zero", "\nred\n", "[new_kind without text]", "## Cell 4 (code)\npass"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if len(images) != 1 || images[0].MediaType != "image/png" || out["shown"] != "cells 1-4 of 4" {
		t.Errorf("%v %v", images, out["shown"])
	}
	if out, images = view(t, tr, map[string]any{"path": "a.ipynb", "offset": 3, "limit": 1}); len(images) != 0 || out["shown"] != "cells 3-3 of 4" || strings.Contains(fmt.Sprint(out["content"]), "plot()") {
		t.Errorf("%v", out)
	}
	put(t, filepath.Join(tr.workdir, "big.ipynb"), `{"cells":[{"cell_type":"code","source":"`+strings.Repeat("x", 90_000)+`"},{"cell_type":"code","source":"small"}]}`)
	if out, _ = view(t, tr, map[string]any{"path": "big.ipynb"}); !strings.Contains(fmt.Sprint(out["error"]), "offset and limit") {
		t.Errorf("%.300v", out)
	}
	if out, _ = view(t, tr, map[string]any{"path": "big.ipynb", "limit": 1}); out["error"] != nil || len(fmt.Sprint(out["content"])) > 60_000 {
		t.Errorf("%.300v", out)
	}
	put(t, filepath.Join(tr.workdir, "bad.ipynb"), "{")
	if out, _ = view(t, tr, map[string]any{"path": "bad.ipynb"}); !strings.Contains(fmt.Sprint(out["error"]), "not a notebook") {
		t.Errorf("%v", out)
	}
}

// @ brings them along, and a Read rule keeps them out of both.
func TestMentionedDocuments(t *testing.T) {
	tr, ex := viewRun(t)
	put(t, filepath.Join(tr.workdir, "short.pdf"), pdf(2, false))
	put(t, filepath.Join(tr.workdir, "long.pdf"), pdf(23, false))
	put(t, filepath.Join(tr.workdir, "secret.pdf"), pdf(2, false))
	put(t, filepath.Join(tr.workdir, "a.ipynb"), `{"cells":[{"cell_type":"code","source":"answer = 42"}]}`)
	writePNG(t, filepath.Join(tr.workdir, "shot.png"), 40, 30)
	tr.cfg.Rules = &runtime.PermissionRules{Deny: []string{"Read(secret.pdf)"}}
	prompt, lines := mentionRun(t, tr, "short.pdf", "a.ipynb", "shot.png", "long.pdf", "secret.pdf")
	want := []string{"Read short.pdf (pages 1-2 of 2)", "Read a.ipynb (cells 1-1 of 1)", "Read shot.png (image/png, 40×30, ", "Not read long.pdf (it has 23 pages; open a part with view_image", `Not read secret.pdf (denied by the rule "Read(secret.pdf)")`}
	for i, w := range want {
		if i >= len(lines) || !strings.HasPrefix(lines[i], w) {
			t.Errorf("%q, want %q", lines, w)
		}
	}
	if !strings.Contains(prompt, "answer = 42") || len(ex.asked) != 1 {
		t.Errorf("%d drawn, %s", len(ex.asked), prompt)
	}
	out := filepath.Join(t.TempDir(), "out.pdf")
	put(t, out, pdf(2, false))
	if _, lines = mentionRun(t, tr, out); len(lines) != 1 || !strings.Contains(lines[0], "outside the working folders") || len(ex.asked) != 1 {
		t.Errorf("outside the project: %q", lines)
	}
	n := 0
	for _, m := range tr.script.requests[0].Messages {
		n += len(m.Images)
	}
	if n != 3 {
		t.Errorf("%d images, want two pages and a picture", n)
	}
	if out, images := view(t, tr, map[string]any{"path": "secret.pdf", "pages": "1"}); !strings.Contains(fmt.Sprint(out["error"]), "denied by the rule") || len(images) != 0 || len(ex.asked) != 1 {
		t.Errorf("%v", out)
	}
	if _, err := os.Stat(filepath.Join(tr.cfg.StateDir, "images")); err != nil {
		t.Error(err)
	}
}
