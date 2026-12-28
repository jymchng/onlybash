//go:build unix

package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// Card #479: a conversation whose file a power cut damaged opens with what can be
// had, says so, and goes on.
func TestADamagedConversationIsMended(t *testing.T) {
	const lost = "user: [The file with this conversation was damaged: "
	for name, c := range map[string]struct {
		damage func([]byte) []byte
		want   string
	}{
		"empty": {func([]byte) []byte { return nil },
			"user: first | assistant: one | user: second | assistant: two | " + lost + "messages read from it: 0 · put back from the list of turns: 4"},
		"zeros": {func(b []byte) []byte { return make([]byte, len(b)) },
			"user: first | assistant: one | user: second | assistant: two | " + lost + "messages read from it: 0 · put back from the list of turns: 4"},
		"cut in the first answer": {func(b []byte) []byte { return b[:strings.Index(string(b), `"one"`)] },
			"user: first | assistant: one | user: second | assistant: two | " + lost + "messages read from it: 1 · put back from the list of turns: 3"},
		"cut in the last answer": {func(b []byte) []byte { return b[:strings.Index(string(b), `"two"`)] },
			"user: first | assistant: one | user: second | assistant: two | " + lost + "messages read from it: 3 · put back from the list of turns: 1"},
	} {
		t.Run(name, func(t *testing.T) {
			dir, ctx := t.TempDir(), context.Background()
			p := model.NewFake([]model.FakeTurn{{Text: "one"}, {Text: "two"}, {Text: "three"}})
			srv := crashServer(t, dir, p, nil)
			crashSeed(t, srv)
			crashTask(t, srv, "tsk_1", "first")
			if err := srv.executor.Run(ctx, "tsk_1"); err != nil {
				t.Fatal(err)
			}
			waitTask(t, srv, "tsk_1")
			crashTask(t, srv, "tsk_2", "second")
			if err := srv.executor.Run(ctx, "tsk_2"); err != nil {
				t.Fatal(err)
			}
			waitTask(t, srv, "tsk_2")
			path := filepath.Join(dir, "sessions", crashSession, "memory", "transcript.json")
			whole, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			broken := c.damage(whole)
			if err := os.WriteFile(path, broken, 0o600); err != nil {
				t.Fatal(err)
			}

			h := httptest.NewServer(srv.API.Handler())
			defer h.Close()
			for _, q := range []string{"?tail=50", ""} {
				res, err := http.Get(h.URL + "/v1/sessions/" + crashSession + "/transcript" + q)
				if err != nil {
					t.Fatal(err)
				}
				body, _ := io.ReadAll(res.Body)
				res.Body.Close()
				if res.StatusCode != http.StatusOK {
					t.Fatalf("%s: %d %s", q, res.StatusCode, body)
				}
			}
			tr := runtime.NewTranscript(path)
			if err := tr.Load(); err != nil {
				t.Fatal(err)
			}
			if got := shapeOf(tr.Entries()); !strings.HasPrefix(got, c.want) {
				t.Fatalf("got  %s\nwant %s", got, c.want)
			}
			if kept, _ := os.ReadFile(path + ".bak"); string(kept) != string(broken) {
				t.Errorf("the damaged file is not kept: %q", kept)
			}
			crashTask(t, srv, "tsk_3", "third")
			if err := srv.executor.Run(ctx, "tsk_3"); err != nil {
				t.Fatal(err)
			}
			waitTask(t, srv, "tsk_3")
			reqs := p.Requests()
			if n := len(reqs[len(reqs)-1].Messages); n != 6 {
				t.Errorf("the model was sent %d messages", n)
			}
		})
	}
}

func shapeOf(entries []runtime.TranscriptEntry) string {
	var parts []string
	for _, e := range entries {
		text := e.Content
		if e.Shown != nil && len(e.Shown.Notices) > 0 {
			text = "[" + e.Shown.Notices[0].Text + ": " + e.Shown.Notices[0].Detail + "]"
		}
		parts = append(parts, e.Role+": "+text)
	}
	return strings.Join(parts, " | ")
}
