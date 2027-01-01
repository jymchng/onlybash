package server

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// A picture a person pasted reaches the model with the prompt, stays in the
// conversation, and its temporary file is gone. A task from elsewhere takes
// none, and no other file can be named.
func TestPastedPictureGoesWithThePrompt(t *testing.T) {
	w := newWakeHarness(t, func(_ context.Context, req model.Request) (*model.Response, error) {
		seen := 0
		for _, m := range req.Messages {
			if m.Role == model.RoleUser {
				seen += len(m.Images)
			}
		}
		last := req.Messages[len(req.Messages)-1].Content
		return say(strings.Repeat("picture ", seen) + map[bool]string{true: "lost"}[strings.Contains(last, runtime.ImageGoneText)])
	})
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewGray(image.Rect(0, 0, 9, 9))); err != nil {
		t.Fatal(err)
	}
	dir := config.PastedImagesDir()
	name := strings.Repeat("a1", 16)
	put := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	project := t.TempDir()
	run := func(session, names string) *core.Task {
		t.Helper()
		meta := map[string]string{InteractiveKey: "true", ProjectDirKey: project}
		if names != "" {
			meta[core.MetaPastedImages] = names
		}
		task := waitTask(t, w.srv, w.mustSubmit(session, "what is [Image #1]?", meta))
		w.quiet(task.SessionID)
		return task
	}
	gone := func(path string) bool { _, err := os.Lstat(path); return os.IsNotExist(err) }

	put(filepath.Join(dir, name), pic.Bytes())
	first := run("", name)
	if first.Result != "picture " || !gone(filepath.Join(dir, name)) {
		t.Errorf("%q (%s), file gone: %v", first.Result, first.Error, gone(filepath.Join(dir, name)))
	}
	if next := run(first.SessionID, ""); next.Result != "picture " {
		t.Errorf("the next turn: %q", next.Result)
	}
	if again := run("", name); again.Result != "lost" {
		t.Errorf("a file that is gone: %q", again.Result)
	}
	put(filepath.Join(dir, name), []byte("not a picture"))
	if bad := run("", name); bad.Result != "lost" || !gone(filepath.Join(dir, name)) {
		t.Errorf("not a picture: %q", bad.Result)
	}

	outside := filepath.Join(config.Home(), strings.Repeat("b2", 16))
	put(outside, pic.Bytes())
	if got := run("", "../"+filepath.Base(outside)); got.Result != "lost" || gone(outside) {
		t.Errorf("a path: %q, file gone: %v", got.Result, gone(outside))
	}
	if err := os.Symlink(outside, filepath.Join(dir, name)); err == nil {
		if got := run("", name); got.Result != "lost" || gone(outside) {
			t.Errorf("a link: %q, file gone: %v", got.Result, gone(outside))
		}
	}
	put(filepath.Join(dir, name), pic.Bytes())
	take := func(x *extensions, k string) {
		task := &core.Task{Metadata: map[string]string{core.MetaPastedImages: name, k: "x"}}
		if refs, _ := x.pastedImages(task, t.TempDir()); refs != nil || gone(filepath.Join(dir, name)) {
			t.Errorf("a task with %q (shared server: %v) took the picture", k, x != w.srv.ext)
		}
	}
	for _, k := range notTyped {
		take(w.srv.ext, k)
	}
	take(&extensions{}, "")
	put(filepath.Join(config.SentImagesDir(), name), pic.Bytes()) // sent to it, not left in its folder
	if refs, lost := (&extensions{}).pastedImages(&core.Task{Metadata: map[string]string{core.MetaPastedImages: name}}, t.TempDir()); len(refs) != 1 || lost != 0 {
		t.Errorf("a shared server does not take a picture that was sent to it: %d lost", lost)
	}

	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, name), old, old); err != nil {
		t.Fatal(err)
	}
	config.SweepPastedImages()
	if !gone(filepath.Join(dir, name)) {
		t.Error("a picture nobody took is kept")
	}
}
