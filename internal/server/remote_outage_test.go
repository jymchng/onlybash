package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/core"
	"github.com/jymchng/onlybash/internal/model"
	"github.com/jymchng/onlybash/internal/runtime"
)

// An hour without the host, at a thousandth of the time: the pauses between
// the attempts are 1 to 30 ms here, 1 to 30 s in the daemon. The turn ends
// there meanwhile. The session says that the host is unreachable, the host is
// not asked without end, and the answer comes, once.
func TestOutageOfAnHour(t *testing.T) {
	if testing.Short() {
		t.Skip("takes 5 s")
	}
	oldMin, oldMax := followerMinBackoff, followerMaxBackoff
	followerMaxBackoff = 30 * time.Millisecond
	t.Cleanup(func() { followerMaxBackoff = oldMax }) // after the daemon has ended
	p := newRemotePair(t, nil, []model.FakeTurn{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "bash", Arguments: `{"command":"sleep 1"}`}}},
		{Text: "done during the outage"},
	})
	followerMinBackoff = time.Millisecond // newRemotePair puts it back
	ctx := context.Background()
	res, err := p.sp.Spawn(ctx, runtime.SpawnRequest{Prompt: "p", Name: "peer", Host: "box", Notify: true, ToolCallID: "call_1", Workspace: &runtime.SpawnWorkspace{Dir: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the turn runs", func() bool { return p.mirror(t, res.SessionID).Remote.Status == mirrorRunning })
	if oldMin != time.Second || oldMax != 30*time.Second {
		t.Errorf("the pauses are %s to %s: the scale of this test is wrong", oldMin, oldMax)
	}
	p.front.setDown(true)
	waitFor(t, "said to be unreachable", func() bool { return p.mirror(t, res.SessionID).Remote.Status == mirrorUnreachable })
	before := len(p.front.requests())
	time.Sleep(3600 * time.Millisecond)
	asked := len(p.front.requests()) - before
	if asked < 10 || asked > 150 {
		t.Errorf("asked %d times in the hour, want about one in 30 s", asked)
	}
	remote := p.mirror(t, res.SessionID).Remote
	if remote.Status != mirrorUnreachable || remote.Reason == "" {
		t.Errorf("%+v", remote)
	}
	if tk, err := p.b.Store.GetTask(ctx, strings.TrimPrefix(res.TaskID, "box:")); err != nil || tk.State != core.TaskCompleted {
		t.Errorf("the turn there: %+v %v", tk, err)
	}
	p.front.setDown(false)
	if got := p.notices(t, 1); len(got) != 1 || !strings.Contains(got[0], "done during the outage") {
		t.Fatalf("notices %q", got)
	}
	waitFor(t, "idle again", func() bool { return p.mirror(t, res.SessionID).Remote.Status == mirrorIdle })
	time.Sleep(200 * time.Millisecond)
	if more := p.a.shells.TakeNotices("ses_spawner"); len(more) != 0 {
		t.Errorf("told again: %q", more)
	}
}
