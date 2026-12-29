package web

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/config"
	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

func pngPicture(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// upload sends the bytes of a picture, as edit changes the request.
func (b *browser) upload(data []byte, edit func(*http.Request)) (int, string) {
	b.l.t.Helper()
	st, body := b.do("POST", "/web/pictures", nil, func(r *http.Request) {
		r.Body, r.ContentLength = io.NopCloser(bytes.NewReader(data)), int64(len(data))
		r.Header.Set("Content-Type", "application/octet-stream")
		if edit != nil {
			edit(r)
		}
	})
	var in struct{ Name string }
	if st == http.StatusCreated && json.Unmarshal([]byte(body), &in) == nil {
		body = in.Name
	}
	return st, body
}

func left(t *testing.T) (names []string) {
	t.Helper()
	entries, _ := os.ReadDir(config.PastedImagesDir())
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// A picture from the browser reaches the model with a new turn, once, and only
// for the device that sent it.
func TestPictures(t *testing.T) {
	var mu sync.Mutex
	var saw []string
	l := newLab(t, func(_ context.Context, req model.Request) model.Message {
		last := req.Messages[len(req.Messages)-1]
		mu.Lock()
		for _, i := range last.Images {
			saw = append(saw, i.MediaType+" "+last.Content)
		}
		mu.Unlock()
		return say("fine")
	})
	b, other := l.browser(), l.browser()
	k := l.over(l.turn("hello", core.PermManual, nil).ID)
	send := func(b *browser, id, text string, names ...string) (int, string) {
		return b.do("POST", "/web/sessions/"+k.SessionID+"/send", map[string]any{"text": text, "id": id, "pictures": names}, nil)
	}

	st, name := b.upload(pngPicture(t, 8), nil)
	if st != 201 || len(left(t)) != 1 {
		t.Fatalf("%d %s, kept: %v", st, name, left(t))
	}
	for what, c := range map[string]struct {
		b     *browser
		names []string
	}{
		"another device": {other, []string{name}}, "a made-up name": {b, []string{strings.Repeat("a", 32)}},
		"twice": {b, []string{name, name}}, "a path": {b, []string{"../" + config.SettingsFile}}, "two lines": {b, []string{name + "\n" + name}},
	} {
		if st, body := send(c.b, "message-x", "look", c.names...); st != 409 || !strings.Contains(body, "picture_gone") {
			t.Errorf("%s: %d %s", what, st, body)
		}
	}
	st, body := send(b, "message-1", "look at [Image #7]", name)
	if st != 202 {
		t.Fatalf("%d %s", st, body)
	}
	var out sent
	_ = json.Unmarshal([]byte(body), &out)
	l.over(out.TaskID)
	if again, second := send(b, "message-1", "look at [Image #7]", name); again != 202 || second != body {
		t.Errorf("the same again: %d %s", again, second)
	}
	if again, second := send(b, "message-1", "something else", name); again != 409 {
		t.Errorf("something else with the same id: %d %s", again, second)
	}
	// The daemon took it, but the answer was lost: it is not counted any more.
	l.web.pictures.kept[name] = &picture{device: "x", bytes: 1}
	l.web.sending.mu.Lock()
	l.web.sending.done, l.web.sending.order = nil, nil
	l.web.sending.mu.Unlock()
	if again, second := send(b, "message-1", "something else", name); again != 409 {
		t.Errorf("something else with the same id, to another server: %d %s", again, second)
	}
	if again, second := send(b, "message-1", "look at [Image #7]", name); again != 202 || second != body || l.web.pictures.kept[name] != nil {
		t.Errorf("after a lost answer: %d %s", again, second)
	}
	if st, body := send(b, "message-2", "once more", name); st != 409 {
		t.Errorf("a second message with it: %d %s", st, body)
	}
	mu.Lock()
	if len(saw) != 1 || !strings.HasPrefix(saw[0], "image/png look at [Image #7]\n[Image #1]") {
		t.Errorf("the model saw %q", saw)
	}
	mu.Unlock()
	if n := left(t); len(n) != 0 {
		t.Errorf("still there: %v", n)
	}
}

// Pictures wait for the end of a turn: what a running one is told is text.
func TestPictureWhileATurnRuns(t *testing.T) {
	hold := make(chan struct{})
	l := newLab(t, func(ctx context.Context, req model.Request) model.Message {
		if req.Messages[len(req.Messages)-1].Content == "slow" {
			select {
			case <-hold:
			case <-ctx.Done():
			}
		}
		return say("fine")
	})
	b := l.browser()
	k := l.turn("slow", core.PermManual, nil)
	_, name := b.upload(pngPicture(t, 8), nil)
	in := map[string]any{"text": "", "id": "message-1", "pictures": []string{name}}
	if st, body := b.do("POST", "/web/sessions/"+k.SessionID+"/send", in, nil); st != 409 || !strings.Contains(body, "turn_runs") {
		t.Errorf("%d %s", st, body)
	}
	close(hold)
	l.over(k.ID)
	if st, body := b.do("POST", "/web/sessions/"+k.SessionID+"/send", in, nil); st != 202 { // a picture alone is a message
		t.Errorf("after it: %d %s", st, body)
	}
}

func TestPicturesThatAreRefused(t *testing.T) {
	l := newLab(t, nil)
	b, good := l.browser(), pngPicture(t, 8)
	set := func(k, v string) func(*http.Request) { return func(r *http.Request) { r.Header.Set(k, v) } }
	for what, c := range map[string]struct {
		data []byte
		edit func(*http.Request)
		want int
	}{
		"no picture":              {[]byte("<svg onload=alert(1)>"), nil, 422},
		"as JSON":                 {good, set("Content-Type", "application/json"), 415},
		"as a form":               {good, set("Content-Type", "multipart/form-data"), 415},
		"another site":            {good, set("Origin", "https://evil.example"), 403},
		"without the key":         {good, set(KeyHeader, ""), 401},
		"more than it may":        {nil, func(r *http.Request) { r.ContentLength = runtime.MaxPictureBytes + 1 }, 413},
		"more, without saying so": {make([]byte, runtime.MaxPictureBytes+1), func(r *http.Request) { r.ContentLength = -1 }, 411},
	} {
		if what == "more than it may" { // it never sends them: the answer comes before
			pr, pw := io.Pipe()
			t.Cleanup(func() { _ = pw.Close() })
			edit := c.edit
			c.edit = func(r *http.Request) { edit(r); r.Body = pr; r.Header.Set("Expect", "100-continue") }
		}
		if st, body := b.upload(c.data, c.edit); st != c.want {
			t.Errorf("%s: %d %s", what, st, body)
		}
	}
	if st, _ := b.do("OPTIONS", "/web/pictures", nil, nil); st < 400 {
		t.Errorf("a question before another site's request: %d", st)
	}
	if n := left(t); len(n) != 0 {
		t.Errorf("kept: %v", n)
	}
	for i := range maxPictures + 1 {
		if st, body := b.upload(good, nil); (st == 201) != (i < maxPictures) || i == maxPictures && st != 409 {
			t.Errorf("picture %d: %d %s", i+1, st, body)
		}
	}
	// Signed out, its pictures go; another device keeps its own.
	other := l.browser()
	other.upload(good, nil)
	if st, _ := b.do("POST", "/web/sign-out", struct{}{}, nil); st != 204 {
		t.Fatal(st)
	}
	if n := left(t); len(n) != 1 {
		t.Errorf("after signing out: %v", n)
	}
	// And one that nobody sends does not stay.
	l.web.pictures.life = 10 * time.Millisecond
	other.upload(good, nil)
	l.until("the end of it", func() bool { return len(left(t)) == 1 })
}
