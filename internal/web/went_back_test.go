package web

import (
	"context"
	"testing"
	"time"

	"github.com/jymchng/onlybash/internal/client"
	"github.com/jymchng/onlybash/internal/core"
)

// A terminal that has the conversation open hears that a browser went back in
// it, and which terminal did when one did.
func TestGoingBackIsTold(t *testing.T) {
	l := newLab(t, nil)
	b := l.browser()
	one := l.over(l.turn("one", core.PermManual, nil).ID)
	two := l.over(l.turnIn(one.SessionID, "two", core.PermManual, nil).ID)
	three := l.over(l.turnIn(one.SessionID, "three", core.PermManual, nil).ID)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stream, err := l.api.StreamNotifications(ctx, map[string]string{"session_id": one.SessionID})
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	heard := func() client.Notification {
		t.Helper()
		for {
			select {
			case n := <-stream.Notifications:
				if n.State == "rewound" {
					return n
				}
			case <-time.After(20 * time.Second):
				t.Fatal("nobody said that it went back")
			}
		}
	}
	at := "/web/sessions/" + one.SessionID + "/rewind"
	if st, out := b.do("POST", at, map[string]any{"task_id": two.ID, "scope": "conversation", "dry_run": true}, nil); st != 200 {
		t.Fatalf("%d %s", st, out)
	}
	if st, out := b.do("POST", at, map[string]any{"task_id": three.ID, "scope": "conversation", "confirmed": true}, nil); st != 200 {
		t.Fatalf("%d %s", st, out)
	}
	if n := heard(); n.SessionID != one.SessionID || n.Type != "session.changed" || n.By != "" {
		t.Errorf("%+v", n)
	}
	if _, err := l.api.AsTerminal("term-9").Rewind(ctx, one.SessionID, client.RewindRequest{TaskID: two.ID, Scope: "conversation"}); err != nil {
		t.Fatal(err)
	}
	if n := heard(); n.By != "term-9" { // the second one: the dry run said nothing
		t.Errorf("%+v", n)
	}
}
