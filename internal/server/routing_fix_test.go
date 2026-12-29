package server

import (
	"context"
	"strings"
	"testing"

	"github.com/jymchng/onlybash/internal/runtime"
)

// An exact session id reaches that session even when an earlier
// recipient carries the same string as a name or alias.
func TestMatchRecipientPrefersSessionID(t *testing.T) {
	t.Parallel()
	sub := &recipient{Recipient: runtime.Recipient{Name: "Sleep and report code", Kind: "subagent", SessionID: "ses_child"}, aliases: []string{"ses_other"}}
	other := &recipient{Recipient: runtime.Recipient{Name: "onlybash-cli", Kind: "session", SessionID: "ses_other"}}
	if got, _ := matchRecipient([]*recipient{sub, other}, "ses_other"); got != other {
		t.Fatalf("matched %+v, want the session ses_other", got)
	}
	if got, _ := matchRecipient([]*recipient{sub, other}, "sleep and"); got != sub {
		t.Fatalf("prefix match = %+v", got)
	}
}

// A name that two subagents share reaches neither: the message went to the
// older one, which had ended, while the other worked.
func TestMatchRecipientRefusesSharedNames(t *testing.T) {
	t.Parallel()
	agent := func(name, id, state, alias string) *recipient {
		return &recipient{Recipient: runtime.Recipient{Name: name, Kind: "subagent", SessionID: id, State: state}, aliases: []string{alias}}
	}
	all := []*recipient{agent("Read it", "ses_a", "idle", "reviewer"), agent("read it", "ses_b", "busy", "reviewer"), agent("Write it", "ses_c", "busy", "writer"),
		{Recipient: runtime.Recipient{Name: "writer", Kind: "session", SessionID: "ses_d"}}}
	for _, name := range []string{"read it", "Reviewer"} {
		if got, alike := matchRecipient(all, name); got != nil || strings.Join(alike, ", ") != "ses_a (idle), ses_b (busy)" {
			t.Errorf("%s: %+v, %q", name, got, alike)
		}
	}
	for name, want := range map[string]string{"ses_b": "ses_b", "writer": "ses_c", "write it": "ses_c"} {
		if got, alike := matchRecipient(all, name); got == nil || got.SessionID != want || len(alike) > 1 {
			t.Errorf("%s: %+v, %q", name, got, alike)
		}
	}
}

// task refuses a session or task id as agent_id instead of spawning a
// subagent named after it.
func TestDelegatorRefusesNonAgentIDs(t *testing.T) {
	srv, exec := executorHarness(t, nil)
	_, task := seedAgentAndTask(t, srv, "delegate please")
	d := &delegator{exec: exec, parent: task}
	for _, ref := range []string{"ses_mxjb5idp0bcc0142534ed591", "tsk_abc"} {
		_, err := d.Delegate(context.Background(), ref, "x")
		if err == nil || !strings.Contains(err.Error(), "not an agent") {
			t.Fatalf("%s: err = %v", ref, err)
		}
	}
	if n := spawnCount(t, srv); n != 0 {
		t.Fatalf("spawned %d agents, want 0", n)
	}
}
