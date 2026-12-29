package server

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// sendsWithoutEnd answers GET path with JSON that never ends.
func (p *remotePair) sendsWithoutEnd(suffix, head, piece string) {
	b, many := p.front.h, strings.Repeat(piece, 64<<10/len(piece)+1)
	p.front.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || !strings.HasSuffix(r.URL.Path, suffix) {
			b.ServeHTTP(w, r)
			return
		}
		_, err := io.WriteString(w, head)
		for err == nil && r.Context().Err() == nil {
			_, err = io.WriteString(w, many)
		}
	})
}

// A host that sends its list of turns without end: the daemon stops reading,
// and the session's row says why.
func TestHostSendsTurnsWithoutEnd(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "done"}})
	res, err := p.sp.Spawn(t.Context(), runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "box", Notify: true, Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	p.notices(t, 1)
	p.sendsWithoutEnd("/v1/tasks", `{"tasks":[`, "{},")
	p.a.remote.follow("box")
	waitFor(t, "the row to say why", func() bool {
		r := p.mirror(t, res.SessionID).Remote
		return r.Status == mirrorUnreachable && strings.Contains(r.Reason, "too large (over 50000 objects)")
	})
}

// An answer without end is told as one that cannot be read, once, and not
// asked for again and again.
func TestHostSendsAnAnswerWithoutEnd(t *testing.T) {
	p := newRemotePair(t, nil, []model.FakeTurn{{Text: "done"}})
	p.sendsWithoutEnd("/result", `{"output":"`, "x")
	if _, err := p.sp.Spawn(t.Context(), runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "box", Notify: true, Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	if got := p.notices(t, 1); !strings.Contains(got[0], "could not be read: ") || !strings.Contains(got[0], "over 32 MB") {
		t.Errorf("%q", got)
	}
}

func TestWhatAHostSaysOfItsSessionIsBounded(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	res := runtime.SpawnResult{SessionID: "ses_1", TaskID: long, Name: long, ProjectDir: long, Worktree: long}
	if boundSpawned(&res); res.TaskID != "" || len(res.Name) > 300 || len(res.ProjectDir) > 5000 || len(res.Worktree) > 5000 {
		t.Errorf("%d %d %d %d", len(res.TaskID), len(res.Name), len(res.ProjectDir), len(res.Worktree))
	}
	if !unreachable(io.ErrUnexpectedEOF) || unreachable(&client.TooLargeError{}) || unreachable(context.Cause(t.Context())) {
		t.Error("what is worth another try")
	}
}
